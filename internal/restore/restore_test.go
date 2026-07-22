// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// buildArchive packs a one-file archive and returns its bytes, checksum, size.
func buildArchive(t *testing.T, name string, contents []byte) ([]byte, string, int64) {
	t.Helper()

	src := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(src, contents, 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	var buf bytes.Buffer
	checksum, size, err := archive.PackFile(&buf, src)
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}
	return buf.Bytes(), checksum, size
}

type fakeAPI struct {
	snapshots []client.Snapshot
	url       string

	askedFor string
}

func (f *fakeAPI) ListSnapshots(context.Context) ([]client.Snapshot, error) {
	return f.snapshots, nil
}

func (f *fakeAPI) DownloadURL(_ context.Context, id string) (string, error) {
	f.askedFor = id
	return f.url, nil
}

func TestRunRestoresNewestSnapshotByDefault(t *testing.T) {
	want := []byte("restored contents")
	body, checksum, size := buildArchive(t, "data.txt", want)

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url: objectStore.URL,
		snapshots: []client.Snapshot{
			{SnapshotID: "newest", SizeBytes: size, Checksum: checksum, State: "committed"},
			{SnapshotID: "older", SizeBytes: size, Checksum: checksum, State: "committed"},
		},
	}

	out := t.TempDir()
	snap, err := Run(context.Background(), api, objectStore.Client(), "", out)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if snap.SnapshotID != "newest" {
		t.Fatalf("restored %q, want the newest snapshot", snap.SnapshotID)
	}
	if api.askedFor != "newest" {
		t.Fatalf("requested download for %q, want newest", api.askedFor)
	}

	got, err := os.ReadFile(filepath.Join(out, "data.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

func TestRunRestoresRequestedSnapshot(t *testing.T) {
	body, checksum, size := buildArchive(t, "data.txt", []byte("x"))

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url: objectStore.URL,
		snapshots: []client.Snapshot{
			{SnapshotID: "newest", SizeBytes: size, Checksum: checksum, State: "committed"},
			{SnapshotID: "older", SizeBytes: size, Checksum: checksum, State: "committed"},
		},
	}

	if _, err := Run(context.Background(), api, objectStore.Client(), "older", t.TempDir()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if api.askedFor != "older" {
		t.Fatalf("requested download for %q, want older", api.askedFor)
	}
}

func TestRunRejectsCorruptedDownloadWithoutWritingFiles(t *testing.T) {
	body, checksum, size := buildArchive(t, "data.txt", []byte("original"))

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One flipped byte: valid length, wrong content.
		corrupted := append([]byte(nil), body...)
		corrupted[len(corrupted)-1] ^= 0xff
		_, _ = w.Write(corrupted)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url:       objectStore.URL,
		snapshots: []client.Snapshot{{SnapshotID: "s1", SizeBytes: size, Checksum: checksum, State: "committed"}},
	}

	out := t.TempDir()
	if _, err := Run(context.Background(), api, objectStore.Client(), "", out); err == nil {
		t.Fatal("Run returned nil error for a corrupted archive")
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("output directory has %d entries, want 0 — nothing may be written on a failed verify", len(entries))
	}
}

func TestRunFailsWhenThereAreNoSnapshots(t *testing.T) {
	api := &fakeAPI{url: "http://unused.invalid"}

	if _, err := Run(context.Background(), api, http.DefaultClient, "", t.TempDir()); err == nil {
		t.Fatal("Run returned nil error when the device has no snapshots")
	}
}

func TestRunFailsForUnknownSnapshotID(t *testing.T) {
	api := &fakeAPI{
		url:       "http://unused.invalid",
		snapshots: []client.Snapshot{{SnapshotID: "s1", State: "committed"}},
	}

	if _, err := Run(context.Background(), api, http.DefaultClient, "nope", t.TempDir()); err == nil {
		t.Fatal("Run returned nil error for an unknown snapshot id")
	}
}
