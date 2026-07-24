// SPDX-License-Identifier: FSL-1.1-ALv2

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/pem-sh/ward/internal/app"
	"github.com/pem-sh/ward/internal/config"
	"github.com/pem-sh/ward/internal/logging"
)

func main() {
	// A bootstrap default so a config-load failure prints in the same format
	// as everything else. app.Run replaces it once the level is known.
	slog.SetDefault(logging.New(os.Stderr, slog.LevelInfo))

	// NotifyContext cancels ctx on the first SIGINT or SIGTERM, which flows
	// into app.Run and triggers a graceful shutdown. A second signal is not
	// caught, so an impatient operator can still force the process down.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}

	if err := app.Run(ctx, cfg); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
