// SPDX-License-Identifier: FSL-1.1-ALv2

package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/blob"
	"github.com/pem-sh/ward/internal/server"
	"github.com/pem-sh/ward/internal/store"
)

func main() {
	addr := os.Getenv("WARD_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	dsn := os.Getenv("WARD_DATABASE_URL")
	if dsn == "" {
		slog.Error("WARD_DATABASE_URL is required")
		os.Exit(1)
	}

	ctx := context.Background()

	// Migrations run before the pool opens. They take an advisory lock and
	// use their own connection, and nothing should serve traffic until the
	// schema they expect actually exists.
	if err := store.Migrate(ctx, dsn); err != nil {
		slog.Error("migrate", "error", err)
		os.Exit(1)
	}

	st, err := store.Open(ctx, dsn)
	if err != nil {
		slog.Error("open store", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	blobs, err := blob.New(ctx, blob.Config{
		Endpoint:        os.Getenv("WARD_S3_ENDPOINT"),
		PresignEndpoint: os.Getenv("WARD_S3_PRESIGN_ENDPOINT"),
		Region:          os.Getenv("WARD_S3_REGION"),
		Bucket:          os.Getenv("WARD_S3_BUCKET"),
		AccessKeyID:     os.Getenv("WARD_S3_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("WARD_S3_SECRET_ACCESS_KEY"),
		// Empty means when_required. Self-hosters on a backend that handles
		// SDK integrity checksums can set when_supported.
		Checksums: os.Getenv("WARD_S3_CHECKSUMS"),
	})
	if err != nil {
		slog.Error("open blob store", "error", err)
		os.Exit(1)
	}

	slog.Info("ward-server listening", "addr", addr)
	if err := http.ListenAndServe(addr, server.New(st, blobs).Routes()); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
