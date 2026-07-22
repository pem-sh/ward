// SPDX-License-Identifier: FSL-1.1-ALv2

package store

import (
	"context"
	"os"
	"testing"
)

// testStore migrates the test database, opens a pool, and truncates every
// table so each test starts from a known-empty state. It skips when
// WARD_TEST_DATABASE_URL is unset so `go test ./...` works without Docker.
func testStore(t *testing.T) *Store {
	t.Helper()

	dsn := os.Getenv("WARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WARD_TEST_DATABASE_URL not set; run `make up` first")
	}
	ctx := context.Background()

	if err := Migrate(ctx, dsn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(s.Close)

	if _, err := s.Pool().Exec(ctx, `TRUNCATE accounts, devices, snapshots CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return s
}

func TestMigrateCreatesTables(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	for _, table := range []string{"accounts", "devices", "snapshots"} {
		var count int
		if err := s.Pool().QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("query %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s has %d rows, want 0", table, count)
		}
	}
}

// Migrate must be safe to run repeatedly — the server calls it on every boot.
func TestMigrateIsIdempotent(t *testing.T) {
	dsn := os.Getenv("WARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WARD_TEST_DATABASE_URL not set; run `make up` first")
	}

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, dsn); err != nil {
			t.Fatalf("Migrate run %d: %v", i+1, err)
		}
	}
}
