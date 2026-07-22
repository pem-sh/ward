// SPDX-License-Identifier: FSL-1.1-ALv2

package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// listen binds an ephemeral loopback port and returns the listener and its URL.
func listen(t *testing.T) (net.Listener, string) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	return ln, "http://" + ln.Addr().String()
}

func TestServeCompletesInFlightRequestThenShutsDown(t *testing.T) {
	ln, url := listen(t)

	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "done")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	served := make(chan error, 1)
	go func() { served <- serve(ctx, ln, h) }()

	type result struct {
		status int
		body   string
		err    error
	}
	got := make(chan result, 1)
	go func() {
		resp, err := http.Get(url)
		if err != nil {
			got <- result{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		got <- result{status: resp.StatusCode, body: string(body), err: err}
	}()

	// Cancel only once the handler is provably mid-request.
	<-started
	cancel()
	close(release)

	select {
	case r := <-got:
		if r.err != nil {
			t.Fatalf("in-flight request failed during shutdown: %v", r.err)
		}
		if r.status != http.StatusOK {
			t.Fatalf("status = %d, want %d", r.status, http.StatusOK)
		}
		if r.body != "done" {
			t.Fatalf("body = %q, want %q", r.body, "done")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request never completed")
	}

	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve returned %v, want nil after a clean shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return after its context was cancelled")
	}
}

func TestServeReturnsErrorWhenServeFails(t *testing.T) {
	ln, _ := listen(t)

	// A closed listener makes Serve fail immediately. serve must surface that
	// error rather than waiting on a context that is never cancelled.
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	served := make(chan error, 1)
	go func() {
		served <- serve(context.Background(), ln, http.NotFoundHandler())
	}()

	select {
	case err := <-served:
		if err == nil {
			t.Fatal("serve returned nil, want the underlying listener error")
		}
		if errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("serve returned %v, want a real failure", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve hung instead of returning the listener error")
	}
}
