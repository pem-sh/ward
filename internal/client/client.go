// SPDX-License-Identifier: Apache-2.0

// Package client is a typed HTTP client for the ward API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to a ward server as one device.
type Client struct {
	baseURL    string
	credential string
	http       *http.Client
}

// New builds a Client. An empty credential is valid for signup only.
func New(baseURL, credential string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		credential: credential,
		http:       &http.Client{Timeout: 60 * time.Second},
	}
}

// APIError is a structured error response from the server.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("ward api: %s: %s (http %d)", e.Code, e.Message, e.StatusCode)
}

// SignupResult is the response to a successful signup.
type SignupResult struct {
	AccountID  string `json:"account_id"`
	DeviceID   string `json:"device_id"`
	Email      string `json:"email"`
	Credential string `json:"credential"`
}

// BeginSnapshotResult carries the presigned URL for a pending snapshot.
type BeginSnapshotResult struct {
	SnapshotID string    `json:"snapshot_id"`
	ObjectKey  string    `json:"object_key"`
	UploadURL  string    `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Snapshot is a stored snapshot as the API reports it.
type Snapshot struct {
	SnapshotID string    `json:"snapshot_id"`
	SourcePath string    `json:"source_path"`
	SizeBytes  int64     `json:"size_bytes"`
	Checksum   string    `json:"checksum"`
	State      string    `json:"state"`
	CreatedAt  time.Time `json:"created_at"`
}

// Signup creates an account and returns its one-time machine credential.
func (c *Client) Signup(ctx context.Context, email, deviceName string) (SignupResult, error) {
	var out SignupResult
	err := c.do(ctx, http.MethodPost, "/v1/signup",
		map[string]string{"email": email, "device_name": deviceName}, &out)
	return out, err
}

// BeginSnapshot registers a pending snapshot and returns where to upload it.
func (c *Client) BeginSnapshot(ctx context.Context, sourcePath string) (BeginSnapshotResult, error) {
	var out BeginSnapshotResult
	err := c.do(ctx, http.MethodPost, "/v1/snapshots",
		map[string]string{"source_path": sourcePath}, &out)
	return out, err
}

// FinalizeSnapshot commits an uploaded snapshot. The server re-reads the
// object and rejects the call if these numbers do not match what it finds.
func (c *Client) FinalizeSnapshot(ctx context.Context, id string, sizeBytes int64, checksum string) (Snapshot, error) {
	var out Snapshot
	err := c.do(ctx, http.MethodPost, "/v1/snapshots/"+id+"/finalize",
		map[string]any{"size_bytes": sizeBytes, "checksum": checksum}, &out)
	return out, err
}

// ListSnapshots returns this device's committed snapshots, newest first.
func (c *Client) ListSnapshots(ctx context.Context) ([]Snapshot, error) {
	var out struct {
		Snapshots []Snapshot `json:"snapshots"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/snapshots", nil, &out); err != nil {
		return nil, err
	}
	return out.Snapshots, nil
}

// DownloadURL returns a presigned URL for a snapshot's archive.
func (c *Client) DownloadURL(ctx context.Context, id string) (string, error) {
	var out struct {
		DownloadURL string `json:"download_url"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/snapshots/"+id+"/download", nil, &out); err != nil {
		return "", err
	}
	return out.DownloadURL, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("client: encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("client: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.credential != "" {
		req.Header.Set("Authorization", "Bearer "+c.credential)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("client: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return decodeAPIError(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("client: decode %s %s response: %w", method, path, err)
	}
	return nil
}

func decodeAPIError(resp *http.Response) error {
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	// A non-JSON body (a proxy error page, say) still has to produce a
	// usable error, so decode failures fall through to the defaults.
	_ = json.NewDecoder(resp.Body).Decode(&envelope)

	apiErr := &APIError{
		StatusCode: resp.StatusCode,
		Code:       envelope.Error.Code,
		Message:    envelope.Error.Message,
	}
	if apiErr.Code == "" {
		apiErr.Code = "UNKNOWN"
		apiErr.Message = resp.Status
	}
	return apiErr
}
