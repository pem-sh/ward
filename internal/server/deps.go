// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// Store is the persistence surface the HTTP handlers use. It is declared here,
// at the consumer, rather than in the store package: it names exactly what the
// handlers call and nothing more, which is what lets tests substitute a fake.
// *store.Store satisfies it implicitly.
type Store interface {
	AccountByID(ctx context.Context, id string) (store.Account, error)
	DeviceByTokenID(ctx context.Context, tokenID string) (store.Device, error)
	TouchDevice(ctx context.Context, deviceID string) error
	CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error)
	CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error)
	SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error)
	SnapshotByID(ctx context.Context, id, deviceID string) (store.Snapshot, error)
	CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error)
	ListSnapshots(ctx context.Context, deviceID string) ([]store.Snapshot, error)
}

// BlobStore is the object-store surface the HTTP handlers use.
// *blob.Store satisfies it implicitly.
type BlobStore interface {
	// Verify reports the stored object's size, SHA-256 and version id.
	Verify(ctx context.Context, key string) (int64, string, string, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error)
}
