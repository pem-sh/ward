// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/pem-sh/ward/internal/credential"
	"github.com/pem-sh/ward/internal/store"
)

// requestRecord returns the single "request" completion record, failing the
// test if there is not exactly one.
func requestRecord(t *testing.T, rec *recorder) slog.Record {
	t.Helper()
	var found []slog.Record
	for _, r := range rec.Records() {
		if r.Message == "request" {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("request records = %d, want 1", len(found))
	}
	return found[0]
}

func mustAttr(t *testing.T, r slog.Record, key string) string {
	t.Helper()
	v, ok := findAttr(r, key)
	if !ok {
		t.Fatalf("attr %q missing from record", key)
	}
	return v.String()
}

func TestMiddlewareLogsCompletionLine(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/nope", nil)

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	r := requestRecord(t, rec)
	if r.Level != slog.LevelInfo {
		t.Errorf("level = %v, want %v", r.Level, slog.LevelInfo)
	}
	if got := mustAttr(t, r, "method"); got != http.MethodGet {
		t.Errorf("method = %q, want %q", got, http.MethodGet)
	}
	if got := mustAttr(t, r, "path"); got != "/v1/nope" {
		t.Errorf("path = %q, want /v1/nope", got)
	}
	if got := mustAttr(t, r, "status"); got != "404" {
		t.Errorf("status = %q, want 404", got)
	}
	if _, ok := findAttr(r, "duration_ms"); !ok {
		t.Error("duration_ms missing")
	}
	if _, err := uuid.Parse(mustAttr(t, r, "request_id")); err != nil {
		t.Errorf("request_id is not a UUID: %v", err)
	}
}

func TestMiddlewareRecordsHandlerStatus(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	if got := mustAttr(t, requestRecord(t, rec), "status"); got != "200" {
		t.Errorf("status = %q, want 200", got)
	}
}

// The compose healthcheck probes /v1/health every 2s. At Info that is ~43k
// lines a day of noise, so it is demoted.
func TestMiddlewareDemotesHealthToDebug(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	if r := requestRecord(t, rec); r.Level != slog.LevelDebug {
		t.Errorf("health level = %v, want %v", r.Level, slog.LevelDebug)
	}
}

func TestMiddlewareAdoptsValidRequestID(t *testing.T) {
	const given = "9f1c2a30-5b4e-4c8a-9f21-6d0e7a3b1c55"

	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/nope", nil)
	req.Header.Set("X-Request-Id", given)
	w := httptest.NewRecorder()

	srv.Routes().ServeHTTP(w, req)

	if got := mustAttr(t, requestRecord(t, rec), "request_id"); got != given {
		t.Errorf("request_id = %q, want %q", got, given)
	}
	if got := w.Header().Get("X-Request-Id"); got != given {
		t.Errorf("echoed header = %q, want %q", got, given)
	}
}

func TestMiddlewareReplacesMalformedRequestID(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/nope", nil)
	req.Header.Set("X-Request-Id", "not-a-uuid")
	w := httptest.NewRecorder()

	srv.Routes().ServeHTTP(w, req)

	got := mustAttr(t, requestRecord(t, rec), "request_id")
	if got == "not-a-uuid" {
		t.Fatal("adopted a malformed request id")
	}
	if _, err := uuid.Parse(got); err != nil {
		t.Errorf("replacement is not a UUID: %v", err)
	}
	if echoed := w.Header().Get("X-Request-Id"); echoed != got {
		t.Errorf("echoed header = %q, want the generated id %q", echoed, got)
	}
}

// Unauthenticated routes have no device; the key must be absent rather than
// present and empty.
func TestMiddlewareOmitsDeviceIDWhenUnauthenticated(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	if _, ok := findAttr(requestRecord(t, rec), "device_id"); ok {
		t.Error("device_id present on an unauthenticated request")
	}
}

// A handler's own log must carry the same request_id as the completion line.
// Signup with a store that fails is the cheapest route that logs: it reaches
// logging.From(r.Context()).Error("create account", ...) without needing auth.
func TestHandlerLogsShareRequestID(t *testing.T) {
	st := &fakeStore{
		createAccountWithDevice: func(context.Context, string, string, string, string, string) (store.Account, store.Device, error) {
			return store.Account{}, store.Device{}, errors.New("boom")
		},
	}

	srv, rec := newTestServer(st, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/signup", strings.NewReader(`{"email":"a@b.c"}`))

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	want := mustAttr(t, requestRecord(t, rec), "request_id")
	var checked int
	for _, r := range rec.Records() {
		if r.Message == "request" {
			continue
		}
		if got := mustAttr(t, r, "request_id"); got != want {
			t.Errorf("record %q has request_id %q, want %q", r.Message, got, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no handler log records to check")
	}
}

func TestMiddlewareIncludesDeviceIDAfterAuth(t *testing.T) {
	cred, err := credential.Generate()
	if err != nil {
		t.Fatalf("credential.Generate: %v", err)
	}

	st := &fakeStore{
		deviceByTokenID: func(context.Context, string) (store.Device, error) {
			return store.Device{ID: "dev_7f3a", AccountID: "acct_1", CredentialHash: cred.Hash}, nil
		},
		touchDevice: func(context.Context, string) error { return nil },
		listSnapshots: func(context.Context, string) ([]store.Snapshot, error) {
			return nil, nil
		},
	}

	srv, rec := newTestServer(st, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil)
	req.Header.Set("Authorization", "Bearer "+cred.Raw)

	srv.Routes().ServeHTTP(httptest.NewRecorder(), req)

	if got := mustAttr(t, requestRecord(t, rec), "device_id"); got != "dev_7f3a" {
		t.Errorf("device_id = %q, want dev_7f3a", got)
	}
}
