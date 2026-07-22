// SPDX-License-Identifier: FSL-1.1-ALv2

package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"github.com/pem-sh/ward/internal/blob"
	"github.com/pem-sh/ward/internal/config"
	"github.com/pem-sh/ward/internal/server"
	"github.com/pem-sh/ward/internal/store"
)

// Run wires the server's dependencies and serves until ctx is cancelled.
//
// It returns nil after a clean shutdown and an error if any startup step or
// the server itself fails. Run never calls os.Exit — the caller decides what a
// failure means.
func Run(ctx context.Context, cfg *config.Config) error {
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

	slog.Info("ward-server listening", "addr", ln.Addr().String())
	return serve(ctx, ln, server.New(st, blobs).Routes())
}
