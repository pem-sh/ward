// SPDX-License-Identifier: FSL-1.1-ALv2

package app

import (
	"context"
	"testing"
	"time"

	"github.com/pem-sh/ward/internal/config"
)

// Run must report startup failures to its caller. The old main exited the
// process from five different places; nothing could observe that.
func TestRunReturnsErrorWhenDatabaseIsUnreachable(t *testing.T) {
	cfg := &config.Config{
		ListenAddr:  "127.0.0.1:0",
		DatabaseURL: "postgres://ward:ward@127.0.0.1:1/ward?sslmode=disable&connect_timeout=1",
	}
	cfg.S3.Bucket = "ward-test"

	done := make(chan error, 1)
	go func() { done <- Run(context.Background(), cfg) }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run returned nil, want a migration error")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run hung instead of returning a startup error")
	}
}
