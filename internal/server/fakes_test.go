// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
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
