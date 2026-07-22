// SPDX-License-Identifier: Apache-2.0

package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pem-sh/ward/internal/client"
)

// fakeAPI records what Run reports and hands back a presigned URL pointing
// at a stand-in object store.
type fakeAPI struct {
	uploadURL string

	beganWithPath string
	finalizedID   string
	finalizedSize int64
	finalizedSum  string
}

func (f *fakeAPI) BeginSnapshot(_ context.Context, sourcePath string) (client.BeginSnapshotResult, error) {
	f.beganWithPath = sourcePath
	return client.BeginSnapshotResult{SnapshotID: "snap-1", UploadURL: f.uploadURL}, nil
}

func (f *fakeAPI) FinalizeSnapshot(_ context.Context, id string, sizeBytes int64, checksum string) (client.Snapshot, error) {
	f.finalizedID, f.finalizedSize, f.finalizedSum = id, sizeBytes, checksum
	return client.Snapshot{SnapshotID: id, SizeBytes: sizeBytes, Checksum: checksum, State: "committed"}, nil
}

func TestRunUploadsAndFinalizesWithVerifiableNumbers(t *testing.T) {
	source := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(source, []byte("some precious bytes"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	var uploaded []byte
	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upload body: %v", err)
		}
		uploaded = body
	}))
	defer objectStore.Close()

	api := &fakeAPI{uploadURL: objectStore.URL}

	snap, err := Run(context.Background(), api, objectStore.Client(), source)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if snap.State != "committed" {
		t.Fatalf("State = %q, want committed", snap.State)
	}
	if !filepath.IsAbs(api.beganWithPath) {
		t.Fatalf("BeginSnapshot got %q, want an absolute path", api.beganWithPath)
	}
	if api.finalizedID != "snap-1" {
		t.Fatalf("finalized id = %q, want snap-1", api.finalizedID)
	}

	// The reported numbers must describe the bytes that actually arrived —
	// this is precisely what the server re-checks at finalize.
	if api.finalizedSize != int64(len(uploaded)) {
		t.Fatalf("reported size %d, but %d bytes were uploaded", api.finalizedSize, len(uploaded))
	}
	sum := sha256.Sum256(uploaded)
	if api.finalizedSum != hex.EncodeToString(sum[:]) {
		t.Fatalf("reported checksum does not match the uploaded bytes")
	}
}

func TestRunFailsWhenTheObjectStoreRejectsTheUpload(t *testing.T) {
	source := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(source, []byte("bytes"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer objectStore.Close()

	api := &fakeAPI{uploadURL: objectStore.URL}

	if _, err := Run(context.Background(), api, objectStore.Client(), source); err == nil {
		t.Fatal("Run returned nil error after a rejected upload")
	}
	if api.finalizedID != "" {
		t.Fatal("Run finalized the snapshot despite the upload failing")
	}
}

func TestRunFailsOnMissingSource(t *testing.T) {
	api := &fakeAPI{uploadURL: "http://unused.invalid"}

	if _, err := Run(context.Background(), api, http.DefaultClient, filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Fatal("Run returned nil error for a missing source file")
	}
}
