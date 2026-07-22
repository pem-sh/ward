// SPDX-License-Identifier: Apache-2.0

// Package backup performs one backup run: pack, upload, finalize.
package backup

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// API is the slice of the ward API a backup run needs.
type API interface {
	BeginSnapshot(ctx context.Context, sourcePath string) (client.BeginSnapshotResult, error)
	FinalizeSnapshot(ctx context.Context, id string, sizeBytes int64, checksum string) (client.Snapshot, error)
}

// Run backs up sourcePath and returns the committed snapshot.
//
// The archive is staged to a temp file rather than buffered in memory: the
// PUT needs a known content length, and P2 targets outgrow RAM.
func Run(ctx context.Context, api API, httpClient *http.Client, sourcePath string) (client.Snapshot, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: resolve %s: %w", sourcePath, err)
	}

	staged, err := os.CreateTemp("", "ward-snapshot-*.tar.zst")
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: create staging file: %w", err)
	}
	defer func() {
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()

	checksum, size, err := archive.PackFile(staged, abs)
	if err != nil {
		return client.Snapshot{}, err
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: rewind staging file: %w", err)
	}

	begun, err := api.BeginSnapshot(ctx, abs)
	if err != nil {
		return client.Snapshot{}, err
	}

	if err := upload(ctx, httpClient, begun.UploadURL, staged, size); err != nil {
		return client.Snapshot{}, err
	}

	return api.FinalizeSnapshot(ctx, begun.SnapshotID, size, checksum)
}

func upload(ctx context.Context, httpClient *http.Client, url string, body io.Reader, size int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, body)
	if err != nil {
		return fmt.Errorf("backup: build upload request: %w", err)
	}
	// Presigned PUTs require an exact length; chunked encoding is rejected.
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/zstd")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("backup: upload: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("backup: upload failed with http %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}
