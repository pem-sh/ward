// SPDX-License-Identifier: FSL-1.1-ALv2

// Package app wires ward-server's dependencies and owns its process lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// shutdownTimeout bounds how long a graceful shutdown may take before the
// remaining connections are dropped.
const shutdownTimeout = 10 * time.Second

// serve runs h on ln until ctx is cancelled, then shuts the server down
// gracefully — in-flight requests finish, new connections are refused.
//
// It takes an already-bound listener rather than an address so that callers,
// including tests, control the binding: a test can listen on :0 and read the
// real port back off ln.Addr().
//
// The select waits on both the serve error and ctx.Done(). Waiting on
// cancellation alone would hang forever if Serve failed immediately.
func serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("app: serve: %w", err)
	case <-ctx.Done():
	}

	// A fresh context: the one that triggered the shutdown is already done.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("app: shutdown: %w", err)
	}
	return nil
}
