// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pem-sh/ward/internal/logging"
	"github.com/pem-sh/ward/internal/store"
)

const (
	uploadURLTTL   = 30 * time.Minute
	downloadURLTTL = 30 * time.Minute

	// Server-set and flat, never derived from client-supplied retention: a
	// compliance-mode lock cannot be shortened once written, so a number an
	// API key can influence is a permanent, billable commitment. P5 enforces
	// this at the storage layer; P1 only records it.
	immutabilityWindow = 30 * 24 * time.Hour
)

type beginSnapshotRequest struct {
	SourcePath string `json:"source_path"`
}

type beginSnapshotResponse struct {
	SnapshotID string    `json:"snapshot_id"`
	ObjectKey  string    `json:"object_key"`
	UploadURL  string    `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type snapshotResponse struct {
	SnapshotID     string     `json:"snapshot_id"`
	SourcePath     string     `json:"source_path"`
	SizeBytes      int64      `json:"size_bytes"`
	Checksum       string     `json:"checksum"`
	State          string     `json:"state"`
	ImmutableUntil *time.Time `json:"immutable_until"`
	CreatedAt      time.Time  `json:"created_at"`
}

type finalizeSnapshotRequest struct {
	SizeBytes int64  `json:"size_bytes"`
	Checksum  string `json:"checksum"`
}

type downloadResponse struct {
	DownloadURL string    `json:"download_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func toSnapshotResponse(s store.Snapshot) snapshotResponse {
	return snapshotResponse{
		SnapshotID:     s.ID,
		SourcePath:     s.SourcePath,
		SizeBytes:      s.SizeBytes,
		Checksum:       s.Checksum,
		State:          s.State,
		ImmutableUntil: s.ImmutableUntil,
		CreatedAt:      s.CreatedAt,
	}
}

func (s *Server) handleBeginSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	var req beginSnapshotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(r.Context(), w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}
	sourcePath := strings.TrimSpace(req.SourcePath)
	if sourcePath == "" {
		writeError(r.Context(), w, http.StatusBadRequest, "INVALID_SOURCE_PATH", "source_path is required")
		return
	}

	snap, err := s.store.CreateSnapshot(r.Context(), dev.ID, sourcePath, "")
	if err != nil {
		logging.From(r.Context()).Error("create snapshot", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not create the snapshot")
		return
	}

	// The key needs the snapshot id, so it is set immediately after insert.
	key := dev.AccountID + "/" + dev.ID + "/" + snap.ID + ".tar.zst"
	snap, err = s.store.SetSnapshotObjectKey(r.Context(), snap.ID, dev.ID, key)
	if err != nil {
		logging.From(r.Context()).Error("set object key", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not create the snapshot")
		return
	}

	uploadURL, expiresAt, err := s.blobs.PresignPut(r.Context(), key, uploadURLTTL)
	if err != nil {
		logging.From(r.Context()).Error("presign upload", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not create an upload url")
		return
	}

	writeJSON(r.Context(), w, http.StatusCreated, beginSnapshotResponse{
		SnapshotID: snap.ID,
		ObjectKey:  key,
		UploadURL:  uploadURL,
		ExpiresAt:  expiresAt,
	})
}

func (s *Server) handleFinalizeSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())
	id := r.PathValue("id")

	var req finalizeSnapshotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(r.Context(), w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}

	snap, err := s.store.SnapshotByID(r.Context(), id, dev.ID)
	if err != nil {
		s.writeSnapshotLookupError(r.Context(), w, err, "load snapshot")
		return
	}

	// Independent verification: re-read what was actually stored rather than
	// trusting the numbers the client just reported.
	size, checksum, versionID, err := s.blobs.Verify(r.Context(), snap.ObjectKey)
	if err != nil {
		logging.From(r.Context()).Error("verify object", "error", err, "snapshot_id", id)
		writeError(r.Context(), w, http.StatusBadRequest, "UPLOAD_NOT_FOUND", "the uploaded object could not be read")
		return
	}
	if size != req.SizeBytes || checksum != req.Checksum {
		logging.From(r.Context()).Warn("checksum mismatch", "snapshot_id", id,
			"stored_size", size, "claimed_size", req.SizeBytes,
			"stored_checksum", checksum, "claimed_checksum", req.Checksum)
		writeError(r.Context(), w, http.StatusBadRequest, "CHECKSUM_MISMATCH",
			"the stored object does not match the reported size and checksum")
		return
	}

	committed, err := s.store.CommitSnapshot(r.Context(), id, dev.ID, size, checksum, versionID, time.Now().Add(immutabilityWindow))
	if err != nil {
		s.writeSnapshotLookupError(r.Context(), w, err, "commit snapshot")
		return
	}

	writeJSON(r.Context(), w, http.StatusOK, toSnapshotResponse(committed))
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	list, err := s.store.ListSnapshots(r.Context(), dev.ID)
	if err != nil {
		logging.From(r.Context()).Error("list snapshots", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not list snapshots")
		return
	}

	out := make([]snapshotResponse, 0, len(list))
	for _, snap := range list {
		out = append(out, toSnapshotResponse(snap))
	}
	writeJSON(r.Context(), w, http.StatusOK, map[string]any{"snapshots": out})
}

func (s *Server) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	snap, err := s.store.SnapshotByID(r.Context(), r.PathValue("id"), dev.ID)
	if err != nil {
		s.writeSnapshotLookupError(r.Context(), w, err, "load snapshot")
		return
	}
	if snap.State != "committed" {
		writeError(r.Context(), w, http.StatusConflict, "SNAPSHOT_NOT_COMMITTED", "this snapshot never finished uploading")
		return
	}

	url, expiresAt, err := s.blobs.PresignGet(r.Context(), snap.ObjectKey, snap.ObjectVersionID, downloadURLTTL)
	if err != nil {
		logging.From(r.Context()).Error("presign download", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not create a download url")
		return
	}

	writeJSON(r.Context(), w, http.StatusOK, downloadResponse{DownloadURL: url, ExpiresAt: expiresAt})
}

func (s *Server) writeSnapshotLookupError(ctx context.Context, w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(ctx, w, http.StatusNotFound, "SNAPSHOT_NOT_FOUND", "snapshot not found")
		return
	}
	logging.From(ctx).Error(what, "error", err)
	writeError(ctx, w, http.StatusInternalServerError, "INTERNAL", "could not access the snapshot")
}
