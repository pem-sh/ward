// SPDX-License-Identifier: FSL-1.1-ALv2

package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/blob"
	"github.com/pem-sh/ward/internal/config"
	"github.com/pem-sh/ward/internal/server"
	"github.com/pem-sh/ward/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}

	ctx := context.Background()

	// Migrations run before the pool opens. They take an advisory lock and
	// use their own connection, and nothing should serve traffic until the
	// schema they expect actually exists.
	if err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
		slog.Error("migrate", "error", err)
		os.Exit(1)
	}

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("open store", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	blobs, err := blob.New(ctx, cfg.BlobConfig())
	if err != nil {
		slog.Error("open blob store", "error", err)
		os.Exit(1)
	}

	slog.Info("ward-server listening", "addr", cfg.ListenAddr)
	if err := http.ListenAndServe(cfg.ListenAddr, server.New(st, blobs).Routes()); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
