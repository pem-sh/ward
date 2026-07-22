// SPDX-License-Identifier: Apache-2.0

// Package restore downloads a snapshot and unpacks it.
package restore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// API is the slice of the ward API a restore needs.
type API interface {
	ListSnapshots(ctx context.Context) ([]client.Snapshot, error)
	DownloadURL(ctx context.Context, id string) (string, error)
}

// Run restores a snapshot into outDir. An empty snapshotID picks the newest.
func Run(ctx context.Context, api API, httpClient *http.Client, snapshotID, outDir string) (client.Snapshot, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	snap, err := resolve(ctx, api, snapshotID)
	if err != nil {
		return client.Snapshot{}, err
	}

	url, err := api.DownloadURL(ctx, snap.SnapshotID)
	if err != nil {
		return client.Snapshot{}, err
	}

	staged, err := os.CreateTemp("", "ward-restore-*.tar.zst")
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("restore: create staging file: %w", err)
	}
	defer func() {
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()

	size, checksum, err := download(ctx, httpClient, url, staged)
	if err != nil {
		return client.Snapshot{}, err
	}

	// Verify before unpacking. A truncated or corrupted download must never
	// overwrite good local files with a partial restore.
	if size != snap.SizeBytes || checksum != snap.Checksum {
		return client.Snapshot{}, fmt.Errorf(
			"restore: snapshot %s failed verification: got %d bytes / %s, want %d bytes / %s",
			snap.SnapshotID, size, checksum, snap.SizeBytes, snap.Checksum)
	}

	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return client.Snapshot{}, fmt.Errorf("restore: rewind staging file: %w", err)
	}
	if err := archive.Unpack(staged, outDir); err != nil {
		return client.Snapshot{}, err
	}

	return snap, nil
}

func resolve(ctx context.Context, api API, snapshotID string) (client.Snapshot, error) {
	list, err := api.ListSnapshots(ctx)
	if err != nil {
		return client.Snapshot{}, err
	}
	if len(list) == 0 {
		return client.Snapshot{}, errors.New("restore: this device has no snapshots yet")
	}
	if snapshotID == "" {
		// ListSnapshots is newest-first.
		return list[0], nil
	}
	for _, snap := range list {
		if snap.SnapshotID == snapshotID {
			return snap, nil
		}
	}
	return client.Snapshot{}, fmt.Errorf("restore: snapshot %s not found", snapshotID)
}

func download(ctx context.Context, httpClient *http.Client, url string, dst io.Writer) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", fmt.Errorf("restore: build download request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("restore: download: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return 0, "", fmt.Errorf("restore: download failed with http %d", resp.StatusCode)
	}

	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(dst, hasher), resp.Body)
	if err != nil {
		return 0, "", fmt.Errorf("restore: read download: %w", err)
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}
