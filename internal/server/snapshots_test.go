// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// withDevice returns a request carrying an authenticated device, as requireAuth
// would have set it.
func withDevice(r *http.Request, dev store.Device) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), deviceContextKey, dev))
}

func testDevice() store.Device {
	return store.Device{ID: "dev-1", AccountID: "acct-1", Name: "laptop"}
}

func TestHandleListSnapshotsReturnsStoredSnapshots(t *testing.T) {
	st := &fakeStore{
		listSnapshots: func(_ context.Context, deviceID string) ([]store.Snapshot, error) {
			if deviceID != "dev-1" {
				t.Errorf("deviceID = %q, want %q", deviceID, "dev-1")
			}
			return []store.Snapshot{
				{ID: "snap-1", SourcePath: "/a.txt", SizeBytes: 10, Checksum: "aa", State: "committed"},
				{ID: "snap-2", SourcePath: "/b.txt", SizeBytes: 20, Checksum: "bb", State: "pending"},
			}, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil), testDevice())

	srv, _ := newTestServer(st, nil)
	srv.handleListSnapshots(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body struct {
		Snapshots []snapshotResponse `json:"snapshots"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Snapshots) != 2 {
		t.Fatalf("snapshots = %d, want 2", len(body.Snapshots))
	}
	if body.Snapshots[0].SnapshotID != "snap-1" {
		t.Fatalf("first snapshot id = %q, want %q", body.Snapshots[0].SnapshotID, "snap-1")
	}
}

func TestHandleDownloadSnapshotPresignsCommittedSnapshot(t *testing.T) {
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	st := &fakeStore{
		snapshotByID: func(_ context.Context, id, deviceID string) (store.Snapshot, error) {
			if id != "snap-1" || deviceID != "dev-1" {
				t.Errorf("SnapshotByID(%q, %q), want (%q, %q)", id, deviceID, "snap-1", "dev-1")
			}
			return store.Snapshot{
				ID:              "snap-1",
				State:           "committed",
				ObjectKey:       "acct-1/dev-1/snap-1.tar.zst",
				ObjectVersionID: "v1",
			}, nil
		},
	}
	blobs := &fakeBlobs{
		presignGet: func(_ context.Context, key, versionID string, _ time.Duration) (string, time.Time, error) {
			if key != "acct-1/dev-1/snap-1.tar.zst" {
				t.Errorf("key = %q, want %q", key, "acct-1/dev-1/snap-1.tar.zst")
			}
			if versionID != "v1" {
				t.Errorf("versionID = %q, want %q", versionID, "v1")
			}
			return "https://example.test/download", expires, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots/snap-1/download", nil), testDevice())
	req.SetPathValue("id", "snap-1")

	srv, _ := newTestServer(st, blobs)
	srv.handleDownloadSnapshot(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body downloadResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.DownloadURL != "https://example.test/download" {
		t.Fatalf("download_url = %q, want %q", body.DownloadURL, "https://example.test/download")
	}
}

// An uncommitted snapshot must be rejected before any presigned URL is minted.
// fakeBlobs has no funcs set, so any call to it panics and fails this test.
func TestHandleDownloadSnapshotRejectsUncommitted(t *testing.T) {
	st := &fakeStore{
		snapshotByID: func(context.Context, string, string) (store.Snapshot, error) {
			return store.Snapshot{ID: "snap-1", State: "pending"}, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots/snap-1/download", nil), testDevice())
	req.SetPathValue("id", "snap-1")

	srv, _ := newTestServer(st, &fakeBlobs{})
	srv.handleDownloadSnapshot(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}
