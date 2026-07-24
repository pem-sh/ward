// SPDX-License-Identifier: FSL-1.1-ALv2

package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/pem-sh/ward/internal/blob"
	"github.com/pem-sh/ward/internal/config"
	"github.com/pem-sh/ward/internal/logging"
	"github.com/pem-sh/ward/internal/server"
	"github.com/pem-sh/ward/internal/store"
)

// Run wires the server's dependencies and serves until ctx is cancelled.
//
// It returns nil after a clean shutdown and an error if any startup step or
// the server itself fails. Run never calls os.Exit — the caller decides what a
// failure means.
func Run(ctx context.Context, cfg *config.Config) error {
	// Built before anything else so migrations and store startup log at the
	// configured level. SetDefault covers any library that reaches for the
	// package-level logger.
	logger := logging.New(os.Stderr, cfg.LogLevel)
	slog.SetDefault(logger)

	// Migrations run before the pool opens. They take an advisory lock and
	// use their own connection, and nothing should serve traffic until the
	// schema they expect actually exists.
	if err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("app: migrate: %w", err)
	}

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("app: open store: %w", err)
	}
	defer st.Close()

	blobs, err := blob.New(ctx, cfg.BlobConfig())
	if err != nil {
		return fmt.Errorf("app: open blob store: %w", err)
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("app: listen on %s: %w", cfg.ListenAddr, err)
	}

	logger.Info("ward-server listening", "addr", ln.Addr().String())
	return serve(ctx, ln, server.New(st, blobs, logger).Routes())
}
