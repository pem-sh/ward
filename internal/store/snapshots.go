// SPDX-License-Identifier: FSL-1.1-ALv2

package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/insert_snapshot.sql
var insertSnapshotSQL string

//go:embed queries/set_snapshot_object_key.sql
var setSnapshotObjectKeySQL string

//go:embed queries/commit_snapshot.sql
var commitSnapshotSQL string

//go:embed queries/select_snapshot_by_id.sql
var selectSnapshotByIDSQL string

//go:embed queries/list_snapshots.sql
var listSnapshotsSQL string

// Snapshot is one complete archived copy of a source path.
type Snapshot struct {
	ID              string     `db:"id"`
	DeviceID        string     `db:"device_id"`
	SourcePath      string     `db:"source_path"`
	ObjectKey       string     `db:"object_key"`
	ObjectVersionID string     `db:"object_version_id"`
	SizeBytes       int64      `db:"size_bytes"`
	Checksum        string     `db:"checksum"`
	Encryption      string     `db:"encryption"`
	State           string     `db:"state"`
	ImmutableUntil  *time.Time `db:"immutable_until"`
	CreatedAt       time.Time  `db:"created_at"`
}

// CreateSnapshot records a pending snapshot before its bytes are uploaded.
func (s *Store) CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, insertSnapshotSQL, pgx.NamedArgs{
		"id":          uuid.NewString(),
		"device_id":   deviceID,
		"source_path": sourcePath,
		"object_key":  objectKey,
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: insert snapshot: %w", err)
	}
	return snap, nil
}

// SetSnapshotObjectKey fills in the object key, which cannot be computed
// until the snapshot id has been generated.
func (s *Store) SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, setSnapshotObjectKeySQL, pgx.NamedArgs{
		"id":         id,
		"device_id":  deviceID,
		"object_key": objectKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: set snapshot object key: %w", err)
	}
	return snap, nil
}

// CommitSnapshot marks a pending snapshot committed with its verified size
// and checksum.
func (s *Store) CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, commitSnapshotSQL, pgx.NamedArgs{
		"id":                id,
		"device_id":         deviceID,
		"size_bytes":        sizeBytes,
		"checksum":          checksum,
		"object_version_id": objectVersionID,
		"immutable_until":   immutableUntil,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: commit snapshot: %w", err)
	}
	return snap, nil
}

// SnapshotByID loads one snapshot belonging to deviceID.
func (s *Store) SnapshotByID(ctx context.Context, id, deviceID string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, selectSnapshotByIDSQL, pgx.NamedArgs{
		"id":        id,
		"device_id": deviceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: select snapshot: %w", err)
	}
	return snap, nil
}

// ListSnapshots returns a device's committed snapshots, newest first.
func (s *Store) ListSnapshots(ctx context.Context, deviceID string) ([]Snapshot, error) {
	list, err := queryAll[Snapshot](ctx, s.pool, listSnapshotsSQL, pgx.NamedArgs{"device_id": deviceID})
	if err != nil {
		return nil, fmt.Errorf("store: list snapshots: %w", err)
	}
	return list, nil
}
