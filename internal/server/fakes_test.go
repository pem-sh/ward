// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// fakeStore implements Store. Each test assigns only the funcs it expects to
// be called; any other call panics rather than returning a silent zero value.
type fakeStore struct {
	accountByID             func(ctx context.Context, id string) (store.Account, error)
	deviceByTokenID         func(ctx context.Context, tokenID string) (store.Device, error)
	touchDevice             func(ctx context.Context, deviceID string) error
	createAccountWithDevice func(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error)
	createSnapshot          func(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error)
	setSnapshotObjectKey    func(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error)
	snapshotByID            func(ctx context.Context, id, deviceID string) (store.Snapshot, error)
	commitSnapshot          func(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error)
	listSnapshots           func(ctx context.Context, deviceID string) ([]store.Snapshot, error)
}

func (f *fakeStore) AccountByID(ctx context.Context, id string) (store.Account, error) {
	if f.accountByID == nil {
		panic("fakeStore: unexpected call to AccountByID")
	}
	return f.accountByID(ctx, id)
}

func (f *fakeStore) DeviceByTokenID(ctx context.Context, tokenID string) (store.Device, error) {
	if f.deviceByTokenID == nil {
		panic("fakeStore: unexpected call to DeviceByTokenID")
	}
	return f.deviceByTokenID(ctx, tokenID)
}

func (f *fakeStore) TouchDevice(ctx context.Context, deviceID string) error {
	if f.touchDevice == nil {
		panic("fakeStore: unexpected call to TouchDevice")
	}
	return f.touchDevice(ctx, deviceID)
}

func (f *fakeStore) CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error) {
	if f.createAccountWithDevice == nil {
		panic("fakeStore: unexpected call to CreateAccountWithDevice")
	}
	return f.createAccountWithDevice(ctx, email, deviceName, tokenID, credentialHash, provisionedVia)
}

func (f *fakeStore) CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error) {
	if f.createSnapshot == nil {
		panic("fakeStore: unexpected call to CreateSnapshot")
	}
	return f.createSnapshot(ctx, deviceID, sourcePath, objectKey)
}

func (f *fakeStore) SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error) {
	if f.setSnapshotObjectKey == nil {
		panic("fakeStore: unexpected call to SetSnapshotObjectKey")
	}
	return f.setSnapshotObjectKey(ctx, id, deviceID, objectKey)
}

func (f *fakeStore) SnapshotByID(ctx context.Context, id, deviceID string) (store.Snapshot, error) {
	if f.snapshotByID == nil {
		panic("fakeStore: unexpected call to SnapshotByID")
	}
	return f.snapshotByID(ctx, id, deviceID)
}

func (f *fakeStore) CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error) {
	if f.commitSnapshot == nil {
		panic("fakeStore: unexpected call to CommitSnapshot")
	}
	return f.commitSnapshot(ctx, id, deviceID, sizeBytes, checksum, objectVersionID, immutableUntil)
}

func (f *fakeStore) ListSnapshots(ctx context.Context, deviceID string) ([]store.Snapshot, error) {
	if f.listSnapshots == nil {
		panic("fakeStore: unexpected call to ListSnapshots")
	}
	return f.listSnapshots(ctx, deviceID)
}

// fakeBlobs implements BlobStore under the same rules as fakeStore.
type fakeBlobs struct {
	verify     func(ctx context.Context, key string) (int64, string, string, error)
	presignPut func(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	presignGet func(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error)
}

func (f *fakeBlobs) Verify(ctx context.Context, key string) (int64, string, string, error) {
	if f.verify == nil {
		panic("fakeBlobs: unexpected call to Verify")
	}
	return f.verify(ctx, key)
}

func (f *fakeBlobs) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if f.presignPut == nil {
		panic("fakeBlobs: unexpected call to PresignPut")
	}
	return f.presignPut(ctx, key, ttl)
}

func (f *fakeBlobs) PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error) {
	if f.presignGet == nil {
		panic("fakeBlobs: unexpected call to PresignGet")
	}
	return f.presignGet(ctx, key, versionID, ttl)
}

// recorder collects records from every handler derived from it, so a
// sub-logger built with With still reports into the same place.
type recorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *recorder) Records() []slog.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.records)
}

// recordingHandler captures slog.Records instead of formatting them, so
// assertions never couple to the handler's rendering.
type recordingHandler struct {
	rec   *recorder
	attrs []slog.Attr
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	r = r.Clone()
	r.AddAttrs(h.attrs...)
	h.rec.mu.Lock()
	defer h.rec.mu.Unlock()
	h.rec.records = append(h.rec.records, r)
	return nil
}

func (h *recordingHandler) WithAttrs(as []slog.Attr) slog.Handler {
	// Clip is required: without it, sibling loggers derived from the same
	// parent share a backing array and overwrite each other's attrs.
	return &recordingHandler{rec: h.rec, attrs: append(slices.Clip(h.attrs), as...)}
}

func (h *recordingHandler) WithGroup(string) slog.Handler { return h }

// newTestServer builds a Server whose logs are captured rather than printed.
func newTestServer(st Store, blobs BlobStore) (*Server, *recorder) {
	rec := &recorder{}
	return New(st, blobs, slog.New(&recordingHandler{rec: rec})), rec
}

// findAttr returns the value of key on rec, if present.
func findAttr(rec slog.Record, key string) (slog.Value, bool) {
	var v slog.Value
	found := false
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v, found = a.Value, true
			return false
		}
		return true
	})
	return v, found
}
