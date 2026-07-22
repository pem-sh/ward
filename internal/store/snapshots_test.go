// SPDX-License-Identifier: FSL-1.1-ALv2

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedDevice(t *testing.T, s *Store, tokenID string) Device {
	t.Helper()
	_, dev, err := s.CreateAccountWithDevice(context.Background(), tokenID+"@example.com", "laptop", tokenID, "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("seed device: %v", err)
	}
	return dev
}

func TestCreateAndCommitSnapshot(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	dev := seedDevice(t, s, "aaaaaaaaaaaaaaaa")

	snap, err := s.CreateSnapshot(ctx, dev.ID, "/tmp/foo.txt", "key/foo.tar.zst")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if snap.State != "pending" {
		t.Fatalf("State = %q, want %q", snap.State, "pending")
	}

	until := time.Now().Add(7 * 24 * time.Hour)
	committed, err := s.CommitSnapshot(ctx, snap.ID, dev.ID, 1234, "abc123", "v1", until)
	if err != nil {
		t.Fatalf("CommitSnapshot: %v", err)
	}
	if committed.State != "committed" {
		t.Fatalf("State = %q, want %q", committed.State, "committed")
	}
	if committed.SizeBytes != 1234 {
		t.Fatalf("SizeBytes = %d, want 1234", committed.SizeBytes)
	}
	// Restores resolve by version id, so it has to survive the round trip.
	if committed.ObjectVersionID != "v1" {
		t.Fatalf("ObjectVersionID = %q, want %q", committed.ObjectVersionID, "v1")
	}
	if committed.ImmutableUntil == nil {
		t.Fatal("ImmutableUntil is nil, want a timestamp")
	}
}

// A device must not be able to finalize or read another device's snapshot.
func TestSnapshotQueriesAreScopedToDevice(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	mine := seedDevice(t, s, "bbbbbbbbbbbbbbbb")
	theirs := seedDevice(t, s, "cccccccccccccccc")

	snap, err := s.CreateSnapshot(ctx, mine.ID, "/tmp/foo.txt", "key/foo.tar.zst")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	if _, err := s.SnapshotByID(ctx, snap.ID, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SnapshotByID across devices err = %v, want ErrNotFound", err)
	}
	if _, err := s.CommitSnapshot(ctx, snap.ID, theirs.ID, 1, "x", "v1", time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CommitSnapshot across devices err = %v, want ErrNotFound", err)
	}
}

// ListSnapshots is newest-first and hides snapshots that never finalized.
func TestListSnapshotsOrdersNewestFirstAndHidesPending(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	dev := seedDevice(t, s, "dddddddddddddddd")
	until := time.Now().Add(7 * 24 * time.Hour)

	for _, path := range []string{"/tmp/first.txt", "/tmp/second.txt"} {
		snap, err := s.CreateSnapshot(ctx, dev.ID, path, "key/"+path)
		if err != nil {
			t.Fatalf("CreateSnapshot %s: %v", path, err)
		}
		if _, err := s.CommitSnapshot(ctx, snap.ID, dev.ID, 10, "sum", "v1", until); err != nil {
			t.Fatalf("CommitSnapshot %s: %v", path, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := s.CreateSnapshot(ctx, dev.ID, "/tmp/never.txt", "key/never"); err != nil {
		t.Fatalf("CreateSnapshot pending: %v", err)
	}

	list, err := s.ListSnapshots(ctx, dev.ID)
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d snapshots, want 2 (pending must be hidden)", len(list))
	}
	if list[0].SourcePath != "/tmp/second.txt" {
		t.Fatalf("first result = %q, want the newest (%q)", list[0].SourcePath, "/tmp/second.txt")
	}
}
