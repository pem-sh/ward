// SPDX-License-Identifier: FSL-1.1-ALv2

// Package store owns all Postgres access for ward-server.
//
// Queries run natively through pgx. The only database/sql in this codebase is
// in Migrate, because goose is deliberately driver-agnostic and takes a
// *sql.DB; there is no pgxpool path into it.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver, for Migrate only
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNotFound is returned by every lookup whose row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is the Postgres-backed persistence layer.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to Postgres and verifies the connection is usable.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping postgres: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the connection pool.
func (s *Store) Close() {
	s.pool.Close()
}

// Pool exposes the underlying pool. Tests use it; handlers must not.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Migrate applies every pending migration and returns.
//
// It opens its own short-lived *sql.DB rather than borrowing the pool: goose
// requires one, and confining it here keeps database/sql out of every other
// file. The session locker takes a Postgres advisory lock for the duration,
// so two server replicas booting at once cannot race each other — migrations
// run on startup, which makes that a real scenario rather than a theoretical
// one.
func Migrate(ctx context.Context, dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("store: open migration connection: %w", err)
	}
	defer func() { _ = db.Close() }()

	// The session locker holds one connection for the whole migration, so the
	// pool needs room for it plus the connection running the migrations.
	db.SetMaxOpenConns(2)

	migrations, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("store: locate migrations: %w", err)
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("store: build migration locker: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations,
		goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("store: build migration provider: %w", err)
	}

	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("store: run migrations: %w", err)
	}
	return nil
}
