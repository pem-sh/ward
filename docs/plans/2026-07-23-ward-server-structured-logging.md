<!--
REUSE-IgnoreStart

This plan quotes SPDX headers as example content. Without this marker, REUSE
reads those quotes as license declarations for the plan itself, and the prose
that follows one on the same line parses as an invalid license expression.
The plan's own license comes from the docs/** glob in REUSE.toml.
-->

# ward-server Structured Logging Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give ward-server a configurable `key=value` logger whose request-scoped sub-loggers correlate every log line back to the request and device that produced it.

**Architecture:** Keep `log/slog` as the API — all 25 existing call sites already speak it — and supply the two things it lacks. A new `internal/logging` package builds a `tint` handler (`key=value`, short timestamp, color only on a TTY) and carries a `*slog.Logger` on the request context. Middleware wraps the whole mux to derive a per-request sub-logger and emit one completion line; handlers retrieve that sub-logger with `logging.From(r.Context())`. The base logger is injected into `Server`, matching the DI stance the app-lifecycle refactor established.

**Tech Stack:** Go 1.25.7, `log/slog`, `github.com/lmittmann/tint` v1.2.0 (zero dependencies), `github.com/caarlos0/env/v11` (already present), `github.com/google/uuid` (already present).

**Spec:** [docs/specs/2026-07-23-ward-server-structured-logging-design.md](../specs/2026-07-23-ward-server-structured-logging-design.md)

## Global Constraints

- **License headers:** every new `.go` file under `internal/logging/`, `internal/server/`, `internal/app/`, `internal/config/`, and `cmd/ward-server/` opens with an `SPDX-License-Identifier` line naming `FSL-1.1-ALv2`, then a blank line. New top-level packages must also be added to a glob in `REUSE.toml`, or `test/license` and `reuse lint` both fail in CI.
- **Formatting:** CI fails on any file `gofmt -l .` reports. Run it before every commit.
- **Linting:** CI runs `golangci-lint` with govet, staticcheck, errcheck, ineffassign, and unused enabled. No unused symbols, no ignored errors.
- **Tests run with `-race`:** CI runs `go test -race ./...`. Anything shared across goroutines needs a mutex.
- **Commits:** conventional commits (`feat:`, `refactor:`, `test:`, `docs:`, `chore:`).
- **Filenames:** lowercase, matching the existing Go convention in this repo.
- **Log key names are snake_case** (`request_id`, `device_id`, `duration_ms`), matching the existing call sites.
- **Do not change any log message string or existing key/value pair.** This work moves *where* the logger comes from, not what is logged. The only new log statement in the entire plan is the middleware's `"request"` line.

---

### Task 1: `internal/logging` package

The whole logging primitive: build a logger, put one on a context, take one off. Nothing else in the plan can start until this exists.

**Files:**
- Create: `internal/logging/logging.go`
- Create: `internal/logging/logging_test.go`
- Modify: `go.mod`, `go.sum` (add `github.com/lmittmann/tint`)
- Modify: `REUSE.toml` (add `internal/logging/**` to the server annotation)
- Modify: `LICENSING.md` (add the package to the server prose list)

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `func New(w io.Writer, level slog.Level) *slog.Logger`
  - `func Into(ctx context.Context, l *slog.Logger) context.Context`
  - `func From(ctx context.Context) *slog.Logger`

- [ ] **Step 1: Add the tint dependency**

```bash
go get github.com/lmittmann/tint@v1.2.0
```

Expected: `go.mod` gains `github.com/lmittmann/tint v1.2.0` in the main `require` block. It has zero dependencies of its own, so `go.sum` grows by only two lines.

- [ ] **Step 2: Write the failing test**

Create `internal/logging/logging_test.go`:

```go
// SPDX-License-Identifier: FSL-1.1-ALv2

package logging

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestNewRespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, slog.LevelWarn)

	l.Info("dropped")
	l.Warn("kept", "k", "v")

	out := buf.String()
	if strings.Contains(out, "dropped") {
		t.Errorf("info record leaked at warn level: %q", out)
	}
	if !strings.Contains(out, "kept") {
		t.Errorf("warn record missing: %q", out)
	}
	if !strings.Contains(out, "k=v") {
		t.Errorf("attrs are not key=value: %q", out)
	}
}

// A non-terminal writer must never get ANSI escapes, which is what keeps both
// piped production output and these tests readable.
func TestNewWithoutTerminalHasNoColor(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("plain")

	if strings.Contains(buf.String(), "\x1b[") {
		t.Errorf("ANSI escape in non-terminal output: %q", buf.String())
	}
}

func TestFromFallsBackToDefault(t *testing.T) {
	if From(context.Background()) != slog.Default() {
		t.Error("From on a bare context did not return slog.Default()")
	}
}

func TestIntoFromRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, slog.LevelInfo).With("request_id", "abc")
	ctx := Into(context.Background(), l)

	if From(ctx) != l {
		t.Fatal("From did not return the logger Into stored")
	}

	From(ctx).Info("hello")
	if !strings.Contains(buf.String(), "request_id=abc") {
		t.Errorf("sub-logger attrs missing from output: %q", buf.String())
	}
}
```

- [ ] **Step 3: Run the test to verify it fails**

Run:
```bash
go test ./internal/logging/
```
Expected: FAIL — `undefined: New`, `undefined: From`, `undefined: Into`.

- [ ] **Step 4: Write the implementation**

Create `internal/logging/logging.go`:

```go
// SPDX-License-Identifier: FSL-1.1-ALv2

// Package logging builds the server's logger and carries request-scoped
// sub-loggers on a context.
//
// The handler is deliberately key=value rather than JSON: these logs are read
// by a person in a terminal, not shipped to an aggregator. Swapping handlers
// is a one-line change in New and touches no call site.
package logging

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/lmittmann/tint"
)

type contextKey string

const loggerContextKey contextKey = "ward.logger"

// New returns a logger writing key=value lines to w at the given level.
//
// Color is enabled only when w is a terminal, so piped output and test buffers
// stay plain and byte-for-byte deterministic.
func New(w io.Writer, level slog.Level) *slog.Logger {
	noColor := true
	if f, ok := w.(*os.File); ok {
		if fi, err := f.Stat(); err == nil {
			noColor = fi.Mode()&os.ModeCharDevice == 0
		}
	}

	return slog.New(tint.NewTextHandler(w, &tint.Options{
		Level:      level,
		TimeFormat: "15:04:05.000",
		NoColor:    noColor,
	}))
}

// Into returns a copy of ctx carrying l.
func Into(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey, l)
}

// From returns the logger stored in ctx, or slog.Default() when ctx carries
// none. It never returns nil: a caller that loses the context still logs, it
// just loses correlation.
func From(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerContextKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
```

- [ ] **Step 5: Run the test to verify it passes**

Run:
```bash
go test -race ./internal/logging/
```
Expected: `ok  github.com/pem-sh/ward/internal/logging`

- [ ] **Step 6: Record the package's license bucket**

`REUSE.toml` is the authoritative path-to-license map and `test/license` fails on any tracked file matching no glob. Add the package to the server annotation table, keeping the list alphabetical:

```toml
    "internal/logging/**",
```

Then add it to the prose list in `LICENSING.md` describing what the server license applies to, alongside `internal/app` and `internal/config`.

Verify both halves:

```bash
go test ./test/license/
```
Expected: PASS. CI additionally runs `reuse lint`, which fails if any file lacks copyright or license information.

- [ ] **Step 7: Format and commit**

```bash
gofmt -l .
go test -race ./internal/logging/ ./test/license/
git add go.mod go.sum internal/logging LICENSING.md REUSE.toml
git commit -m "feat(logging): add key=value logger with context propagation"
```
Expected: `gofmt -l .` prints nothing.

---

### Task 2: `WARD_LOG_LEVEL` configuration

`caarlos0/env` parses `slog.Level` natively through `encoding.TextUnmarshaler`, so this is one struct field and no parsing code. Verified behavior: unset → `INFO`, `debug` → `DEBUG`, `WARN` → `WARN`, `Error` → `ERROR`, `bogus` → `Load()` returns an error.

**Files:**
- Modify: `internal/config/config.go:23-31` (add the field)
- Modify: `internal/config/config_test.go` (add cases)

**Interfaces:**
- Consumes: nothing.
- Produces: `Config.LogLevel` of type `slog.Level`, read by Task 7.

- [ ] **Step 1: Write the failing tests**

Append to `internal/config/config_test.go` (and add `"log/slog"` to its import block):

```go
func TestLoadDefaultsLogLevelToInfo(t *testing.T) {
	setRequired(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelInfo)
	}
}

func TestLoadParsesLogLevel(t *testing.T) {
	// slog's own parser is case-insensitive; confirm we inherit that rather
	// than forcing operators to remember a casing convention.
	for _, tc := range []struct {
		env  string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"INFO", slog.LevelInfo},
		{"Warn", slog.LevelWarn},
		{"error", slog.LevelError},
	} {
		t.Run(tc.env, func(t *testing.T) {
			setRequired(t)
			t.Setenv("WARD_LOG_LEVEL", tc.env)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.LogLevel != tc.want {
				t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, tc.want)
			}
		})
	}
}

func TestLoadInvalidLogLevel(t *testing.T) {
	setRequired(t)
	t.Setenv("WARD_LOG_LEVEL", "bogus")

	if _, err := Load(); err == nil {
		t.Fatal("Load succeeded with invalid WARD_LOG_LEVEL, want error")
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run:
```bash
go test ./internal/config/ -run 'LogLevel' -v
```
Expected: FAIL to compile — `cfg.LogLevel undefined (type Config has no field or method LogLevel)`.

- [ ] **Step 3: Add the field**

In `internal/config/config.go`, add `"log/slog"` to the import block and add this field to `Config`, directly below `DatabaseURL`:

```go
	// LogLevel is the minimum severity that reaches stderr. slog.Level
	// implements encoding.TextUnmarshaler, so env parses "debug", "INFO",
	// "warn", "error" (any case) with no help from us, and rejects anything
	// else before the server starts.
	LogLevel slog.Level `env:"WARD_LOG_LEVEL" envDefault:"info"`
```

Do **not** add anything to `validate()` — env's parse error already stops `Load()`.

- [ ] **Step 4: Run the tests to verify they pass**

Run:
```bash
go test -race ./internal/config/ -v
```
Expected: PASS, including the four `TestLoadParsesLogLevel` subtests and the pre-existing config tests.

- [ ] **Step 5: Format and commit**

```bash
gofmt -l .
git add internal/config
git commit -m "feat(config): read log level from WARD_LOG_LEVEL"
```

---

### Task 3: Thread context through the response writers

`writeJSON` logs when JSON encoding fails after the status line is committed — the one place an error can only be logged, never returned. Without a context it would be the single uncorrelated line in the server. Every call site already holds `r.Context()`, so threading it is mechanical and the compiler finds all of them.

**Files:**
- Modify: `internal/server/server.go:42-57` (both function signatures)
- Modify: `internal/server/auth.go:87-89` (`unauthorized`) and its 5 call sites at lines 27, 33, 42, 50, 54
- Modify: `internal/server/account.go:26,30,34`
- Modify: `internal/server/signup.go:29,35,47,54,59`
- Modify: `internal/server/snapshots.go` (13 `writeError`, 4 `writeJSON`, 3 `writeSnapshotLookupError` calls, plus the `writeSnapshotLookupError` definition at line 197)

**Interfaces:**
- Consumes: `logging.From` from Task 1.
- Produces:
  - `func writeJSON(ctx context.Context, w http.ResponseWriter, status int, body any)`
  - `func writeError(ctx context.Context, w http.ResponseWriter, status int, code, message string)`
  - `func unauthorized(ctx context.Context, w http.ResponseWriter)`
  - `func (s *Server) writeSnapshotLookupError(ctx context.Context, w http.ResponseWriter, err error, what string)`

- [ ] **Step 1: Change the two writer signatures**

In `internal/server/server.go`, replace lines 40-57 with:

```go
// writeJSON serializes body as the response. Encoding failures are logged
// rather than returned: the status line is already committed by then.
func writeJSON(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logging.From(ctx).Error("write json response", "error", err)
	}
}

// writeError emits the P1 error envelope. P7 extends this shape with
// "hint" and "retryable"; the nesting under "error" exists now so that
// addition stays additive.
func writeError(ctx context.Context, w http.ResponseWriter, status int, code, message string) {
	writeJSON(ctx, w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
```

Update the import block in `server.go` — drop `"log/slog"`, add `"context"` and `"github.com/pem-sh/ward/internal/logging"`:

```go
import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/pem-sh/ward/internal/logging"
)
```

And update `handleHealth` at line 36:

```go
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(r.Context(), w, http.StatusOK, map[string]string{"status": "ok"})
}
```

- [ ] **Step 2: Run the build to enumerate every broken call site**

Run:
```bash
go build ./... 2>&1 | head -40
```
Expected: FAIL — roughly 30 `not enough arguments in call to writeJSON/writeError` errors across `account.go`, `signup.go`, `auth.go`, and `snapshots.go`. This list is the work queue for the next step.

- [ ] **Step 3: Thread `ctx` through every call site**

Mechanical rule: insert `r.Context()` as the first argument. Every handler already has `r` in scope.

In `internal/server/auth.go`, change `unauthorized` and its callers:

```go
func unauthorized(ctx context.Context, w http.ResponseWriter) {
	writeError(ctx, w, http.StatusUnauthorized, "UNAUTHORIZED", "a valid machine credential is required")
}
```

All five calls inside `requireAuth` become `unauthorized(r.Context(), w)`.

In `internal/server/snapshots.go`, change the helper and its three callers:

```go
func (s *Server) writeSnapshotLookupError(ctx context.Context, w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(ctx, w, http.StatusNotFound, "SNAPSHOT_NOT_FOUND", "snapshot not found")
		return
	}
	slog.Error(what, "error", err)
	writeError(ctx, w, http.StatusInternalServerError, "INTERNAL", "could not access the snapshot")
}
```

Its callers become `s.writeSnapshotLookupError(r.Context(), w, err, "load snapshot")` and `s.writeSnapshotLookupError(r.Context(), w, err, "commit snapshot")`.

Add `"context"` to the import block of `auth.go` (already present) and `snapshots.go` (not present — add it).

Leave every `slog.*` call exactly as it is. Task 4 migrates those.

- [ ] **Step 4: Verify the build and the existing tests**

Run:
```bash
go build ./... && go test -race ./internal/server/
```
Expected: build succeeds, all existing server tests PASS. No test needed for this task — it is a pure signature change with no behavior change, and the compiler is the verification.

- [ ] **Step 5: Confirm no call site was missed**

Run:
```bash
grep -rn "writeJSON(w\|writeError(w\|unauthorized(w\|writeSnapshotLookupError(w" internal/server/
```
Expected: no output. Any hit is a call site still passing `w` first.

- [ ] **Step 6: Format and commit**

```bash
gofmt -l .
git add internal/server
git commit -m "refactor(server): thread request context through response writers"
```

---

### Task 4: Migrate handler logging to the context logger

Swap the receiver on the 21 remaining `slog.*` calls in `internal/server`. Messages and key/value pairs stay byte-identical. Until Task 5 lands, `logging.From` returns `slog.Default()`, so behavior is unchanged — this task only moves where the logger comes from.

**Files:**
- Modify: `internal/server/auth.go:40,48,59`
- Modify: `internal/server/account.go:29`
- Modify: `internal/server/signup.go:46,53`
- Modify: `internal/server/snapshots.go:86,95,102,135,140,162,189,202`

**Interfaces:**
- Consumes: `logging.From` from Task 1; the `ctx`-carrying signatures from Task 3.
- Produces: nothing new.

- [ ] **Step 1: Replace every `slog.` receiver**

In each of the four files, replace `slog.Error(` / `slog.Warn(` with `logging.From(r.Context()).Error(` / `.Warn(`.

Two calls are not inside a handler and take the `ctx` parameter instead of `r.Context()`:

- `snapshots.go:202`, inside `writeSnapshotLookupError`, becomes:
  ```go
  logging.From(ctx).Error(what, "error", err)
  ```
- `server.go`'s `writeJSON` was already converted in Task 3.

Worked example — `internal/server/account.go:29`:

```go
		logging.From(r.Context()).Error("load account", "error", err)
```

Worked example — `internal/server/snapshots.go:140`, preserving the multi-line layout:

```go
		logging.From(r.Context()).Warn("checksum mismatch", "snapshot_id", id,
			"stored_size", size, "claimed_size", req.SizeBytes,
			"stored_checksum", checksum, "claimed_checksum", req.Checksum)
```

In each of the four files, remove `"log/slog"` from the import block and add `"github.com/pem-sh/ward/internal/logging"`.

- [ ] **Step 2: Verify no `slog` reference remains in the server package**

Run:
```bash
grep -rn "slog\." internal/server/*.go
```
Expected: no output. `internal/server` no longer references `slog` directly at all.

- [ ] **Step 3: Verify the build and existing tests**

Run:
```bash
go build ./... && go test -race ./internal/server/
```
Expected: build succeeds, all existing server tests PASS. Behavior is identical — `From` falls back to `slog.Default()` until Task 5 populates the context.

- [ ] **Step 4: Format and commit**

```bash
gofmt -l .
git add internal/server
git commit -m "refactor(server): log through the request context logger"
```

---

### Task 5: Request logging middleware

The behavioral heart of the change: a logger on `Server`, a per-request sub-logger, a request ID, and one completion line per request.

**Files:**
- Create: `internal/server/middleware.go`
- Create: `internal/server/middleware_test.go`
- Modify: `internal/server/server.go:12-34` (`Server` struct, `New`, `Routes`)
- Modify: `internal/server/fakes_test.go` (add `recorder`, `recordingHandler`, `newTestServer`)
- Modify: `internal/server/server_test.go:16`, `internal/server/signup_test.go:17,39`, `internal/server/auth_test.go:27`, `internal/server/snapshots_test.go:42,92,119` (updated `New` calls)

**Interfaces:**
- Consumes: `logging.New`, `logging.Into`, `logging.From` from Task 1.
- Produces:
  - `func New(st Store, blobs BlobStore, logger *slog.Logger) *Server`
  - `const healthPath = "/v1/health"`
  - `type requestScope struct { http.ResponseWriter; status int; deviceID string }`
  - `func scopeFromContext(ctx context.Context) *requestScope` — **returns nil when absent**
  - `func newTestServer(st Store, blobs BlobStore) (*Server, *recorder)` (test helper)
  - `func (r *recorder) Records() []slog.Record` and `func findAttr(rec slog.Record, key string) (slog.Value, bool)` (test helpers)

- [ ] **Step 1: Add the recording test handler**

Append to `internal/server/fakes_test.go` (add `"context"` — already imported — plus `"log/slog"`, `"slices"`, `"sync"` to its import block):

```go
// recorder collects records from every handler derived from it, so a
// sub-logger built with With still reports into the same place.
type recorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *recorder) Records() []slog.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.records)
}

// recordingHandler captures slog.Records instead of formatting them, so
// assertions never couple to the handler's rendering.
type recordingHandler struct {
	rec   *recorder
	attrs []slog.Attr
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	r = r.Clone()
	r.AddAttrs(h.attrs...)
	h.rec.mu.Lock()
	defer h.rec.mu.Unlock()
	h.rec.records = append(h.rec.records, r)
	return nil
}

func (h *recordingHandler) WithAttrs(as []slog.Attr) slog.Handler {
	// Clip is required: without it, sibling loggers derived from the same
	// parent share a backing array and overwrite each other's attrs.
	return &recordingHandler{rec: h.rec, attrs: append(slices.Clip(h.attrs), as...)}
}

func (h *recordingHandler) WithGroup(string) slog.Handler { return h }

// newTestServer builds a Server whose logs are captured rather than printed.
func newTestServer(st Store, blobs BlobStore) (*Server, *recorder) {
	rec := &recorder{}
	return New(st, blobs, slog.New(&recordingHandler{rec: rec})), rec
}

// findAttr returns the value of key on rec, if present.
func findAttr(rec slog.Record, key string) (slog.Value, bool) {
	var v slog.Value
	found := false
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v, found = a.Value, true
			return false
		}
		return true
	})
	return v, found
}
```

- [ ] **Step 2: Write the failing middleware tests**

Create `internal/server/middleware_test.go`:

```go
// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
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
func TestHandlerLogsShareRequestID(t *testing.T) {
	srv, rec := newTestServer(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/signup", nil)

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
```

> `POST /v1/signup` with a nil body produces an `INVALID_BODY` 400 without touching the store, so `newTestServer(nil, nil)` is safe. If `TestHandlerLogsShareRequestID` reports "no handler log records to check", that path legitimately logs nothing — Step 7 has the fix.

- [ ] **Step 3: Run the tests to verify they fail**

Run:
```bash
go test ./internal/server/ -run Middleware 2>&1 | head -20
```
Expected: FAIL to compile — `undefined: newTestServer`, and `too many arguments in call to New`.

- [ ] **Step 4: Give `Server` a logger**

In `internal/server/server.go`, replace the struct, constructor, and `Routes`:

```go
// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store  Store
	blobs  BlobStore
	logger *slog.Logger
}

// New builds a Server over the given store, object store, and logger. The
// logger is the base every request's sub-logger derives from.
func New(st Store, blobs BlobStore, logger *slog.Logger) *Server {
	return &Server{store: st, blobs: blobs, logger: logger}
}

// healthPath is the liveness route. It is a constant so the mux registration
// and the middleware's log-level demotion cannot drift apart.
const healthPath = "/v1/health"

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+healthPath, s.handleHealth)
	mux.HandleFunc("POST /v1/signup", s.handleSignup)
	mux.HandleFunc("GET /v1/account", s.requireAuth(s.handleGetAccount))
	mux.HandleFunc("POST /v1/snapshots", s.requireAuth(s.handleBeginSnapshot))
	mux.HandleFunc("POST /v1/snapshots/{id}/finalize", s.requireAuth(s.handleFinalizeSnapshot))
	mux.HandleFunc("GET /v1/snapshots", s.requireAuth(s.handleListSnapshots))
	mux.HandleFunc("GET /v1/snapshots/{id}/download", s.requireAuth(s.handleDownloadSnapshot))
	return s.withRequestLogging(mux)
}
```

Add `"log/slog"` back to `server.go`'s import block (it is needed for the `*slog.Logger` field type).

- [ ] **Step 5: Write the middleware**

Create `internal/server/middleware.go`:

```go
// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/pem-sh/ward/internal/logging"
)

const scopeContextKey contextKey = "ward.scope"

// requestScope carries the per-request state the completion line needs but
// cannot read back from the handler: the status the handler wrote, and the
// device requireAuth resolved.
//
// Embedding http.ResponseWriter drops the optional interfaces (Flusher,
// Hijacker, io.ReaderFrom). That is deliberate: every route returns a buffered
// JSON body and downloads are presigned URLs the client fetches straight from
// S3, so nothing here streams or hijacks. Add pass-through methods if that
// changes.
type requestScope struct {
	http.ResponseWriter
	status   int
	deviceID string
}

func (rs *requestScope) WriteHeader(code int) {
	rs.status = code
	rs.ResponseWriter.WriteHeader(code)
}

func withScope(ctx context.Context, rs *requestScope) context.Context {
	return context.WithValue(ctx, scopeContextKey, rs)
}

// scopeFromContext returns the request's scope, or nil when there is none.
// Handler unit tests call handlers directly, without the middleware, so
// callers must nil-check rather than assume.
func scopeFromContext(ctx context.Context) *requestScope {
	rs, _ := ctx.Value(scopeContextKey).(*requestScope)
	return rs
}

// withRequestLogging derives a sub-logger for each request, makes it available
// to handlers through the context, and logs one completion line.
func (s *Server) withRequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := resolveRequestID(r)
		w.Header().Set("X-Request-Id", reqID)

		log := s.logger.With(
			"request_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
		)

		// StatusOK by default: a handler that writes a body without calling
		// WriteHeader has still sent a 200.
		scope := &requestScope{ResponseWriter: w, status: http.StatusOK}
		ctx := logging.Into(withScope(r.Context(), scope), log)

		start := time.Now()
		next.ServeHTTP(scope, r.WithContext(ctx))
		elapsed := time.Since(start)

		// The compose healthcheck probes health every 2s. Logging that at Info
		// would bury everything else, so it only appears at debug.
		level := slog.LevelInfo
		if r.URL.Path == healthPath {
			level = slog.LevelDebug
		}

		args := []any{
			"status", scope.status,
			"duration_ms", roundMillis(elapsed),
		}
		if scope.deviceID != "" {
			args = append(args, "device_id", scope.deviceID)
		}
		log.Log(ctx, level, "request", args...)
	})
}

// resolveRequestID honors the caller's X-Request-Id only when it is a UUID, so
// the field stays a known shape no matter what a client sends. uuid.Parse
// accepts several textual forms, so re-emitting String() normalizes them.
func resolveRequestID(r *http.Request) string {
	if hdr := r.Header.Get("X-Request-Id"); hdr != "" {
		if id, err := uuid.Parse(hdr); err == nil {
			return id.String()
		}
	}
	return uuid.NewString()
}

// roundMillis converts d to milliseconds with three decimals, so a
// sub-millisecond request reads as 0.412 rather than collapsing to 0.
func roundMillis(d time.Duration) float64 {
	return math.Round(float64(d.Nanoseconds())/1e3) / 1e3
}
```

- [ ] **Step 6: Update the six existing `New` call sites**

Replace each with the test helper, discarding the recorder where the test does not assert on logs:

- `internal/server/server_test.go:16` → `srv, _ := newTestServer(nil, nil)` then `srv.Routes().ServeHTTP(rec, req)`
- `internal/server/signup_test.go:17` → `srv, _ := newTestServer(nil, nil)` then `srv.Routes().ServeHTTP(rec, req)`
- `internal/server/signup_test.go:39` → `srv, _ := newTestServer(nil, nil)` then `srv.Routes().ServeHTTP(rec, req)`
- `internal/server/auth_test.go:27` → `srv, _ := newTestServer(nil, nil)` then `h := srv.requireAuth(func(http.ResponseWriter, *http.Request) { called = true })`
- `internal/server/snapshots_test.go:42` → `srv, _ := newTestServer(st, nil)` then `srv.handleListSnapshots(rec, req)`
- `internal/server/snapshots_test.go:92` → `srv, _ := newTestServer(st, blobs)`
- `internal/server/snapshots_test.go:119` → `srv, _ := newTestServer(st, &fakeBlobs{})`

Watch for shadowing: `server_test.go` and `signup_test.go` already use `rec` for the `*httptest.ResponseRecorder`. Use `_` for the recorder there, or rename.

- [ ] **Step 7: Run the tests to verify they pass**

Run:
```bash
go test -race ./internal/server/ -v 2>&1 | tail -40
```
Expected: PASS, including all seven `TestMiddleware*` tests and `TestHandlerLogsShareRequestID`.

If `TestHandlerLogsShareRequestID` fails with "no handler log records to check", the signup 400 path legitimately logs nothing. Fix the test, not the middleware: point it at a route that does log, by giving `newTestServer` a `fakeStore` whose `createAccountWithDevice` returns an error and posting a valid signup body — that hits `logging.From(r.Context()).Error("create account", ...)`.

- [ ] **Step 8: Format and commit**

```bash
gofmt -l .
go test -race ./internal/server/
git add internal/server
git commit -m "feat(server): log one correlated line per request"
```

---

### Task 6: Attach the device to authenticated requests

Two writes in `requireAuth`: one so the completion line reports the device, one so every handler log downstream carries it.

**Files:**
- Modify: `internal/server/auth.go:57-63`
- Modify: `internal/server/middleware_test.go` (add the authenticated case)

**Interfaces:**
- Consumes: `scopeFromContext` and `logging.Into`/`From` from Task 5.
- Produces: nothing new.

- [ ] **Step 1: Write the failing test**

Append to `internal/server/middleware_test.go` (add `"github.com/pem-sh/ward/internal/credential"` and `"github.com/pem-sh/ward/internal/store"` to its import block):

```go
func TestMiddlewareIncludesDeviceIDAfterAuth(t *testing.T) {
	cred, err := credential.Generate()
	if err != nil {
		t.Fatalf("credential.Generate: %v", err)
	}

	st := &fakeStore{
		deviceByTokenID: func(_ context.Context, tokenID string) (store.Device, error) {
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
```

Add `"context"` to the `middleware_test.go` import block.

- [ ] **Step 2: Run the test to verify it fails**

Run:
```bash
go test ./internal/server/ -run TestMiddlewareIncludesDeviceIDAfterAuth -v
```
Expected: FAIL — `attr "device_id" missing from record`.

- [ ] **Step 3: Enrich the request in `requireAuth`**

In `internal/server/auth.go`, replace line 62 (the `next(...)` call) with:

```go
		// The scope is absent when a handler test calls requireAuth directly,
		// without the middleware that allocates it.
		if scope := scopeFromContext(r.Context()); scope != nil {
			scope.deviceID = dev.ID
		}

		ctx := context.WithValue(r.Context(), deviceContextKey, dev)
		ctx = logging.Into(ctx, logging.From(ctx).With("device_id", dev.ID))
		next(w, r.WithContext(ctx))
```

Leave the three `logging.From(r.Context())` calls earlier in `requireAuth` alone — they fire before the device is known, or because verification failed, and already pass `device_id` explicitly where they have it.

- [ ] **Step 4: Run the tests to verify they pass**

Run:
```bash
go test -race ./internal/server/ -v 2>&1 | tail -30
```
Expected: PASS. `TestRequireAuth*` in `auth_test.go` must still pass — it calls `requireAuth` directly with no middleware, which is exactly what the nil check protects.

- [ ] **Step 5: Format and commit**

```bash
gofmt -l .
git add internal/server
git commit -m "feat(server): attach device_id to authenticated request logs"
```

---

### Task 7: Startup wiring and end-to-end verification

Build the configured logger, promote it to the default, inject it, and confirm the whole thing works against the real stack.

**Files:**
- Modify: `cmd/ward-server/main.go:16-33`
- Modify: `internal/app/app.go:22-48`

**Interfaces:**
- Consumes: `logging.New` (Task 1), `Config.LogLevel` (Task 2), `server.New` (Task 5).
- Produces: nothing new.

- [ ] **Step 1: Install a bootstrap logger in `main`**

In `cmd/ward-server/main.go`, add `"github.com/pem-sh/ward/internal/logging"` to the imports and make this the first statement of `main`:

```go
func main() {
	// A bootstrap default so a config-load failure prints in the same format
	// as everything else. app.Run replaces it once the level is known.
	slog.SetDefault(logging.New(os.Stderr, slog.LevelInfo))

	// NotifyContext cancels ctx on the first SIGINT or SIGTERM, which flows
	// into app.Run and triggers a graceful shutdown. A second signal is not
	// caught, so an impatient operator can still force the process down.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
```

The rest of `main` is unchanged.

- [ ] **Step 2: Build and inject the configured logger in `app.Run`**

In `internal/app/app.go`, add `"os"` and `"github.com/pem-sh/ward/internal/logging"` to the imports. Insert the logger construction as the first statement of `Run`, before the migration:

```go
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
```

Then replace the two lines at the end of `Run`:

```go
	logger.Info("ward-server listening", "addr", ln.Addr().String())
	return serve(ctx, ln, server.New(st, blobs, logger).Routes())
```

- [ ] **Step 3: Verify the build and the full unit suite**

Run:
```bash
go build ./... && go test -race ./...
```
Expected: build succeeds; all packages PASS. Store and blob integration tests skip without `WARD_TEST_*` set — that is expected.

- [ ] **Step 4: Confirm the default level is quiet and debug is loud**

Run:
```bash
make up
docker compose logs ward-server --no-color | tail -20
```
Expected: a `ward-server listening addr=...` line and **no** `request ... path=/v1/health` lines, despite the 2s healthcheck. Timestamps read `20:46:50.343`, levels read `INF`/`WRN`/`ERR`.

Then confirm debug works:
```bash
WARD_LOG_LEVEL=debug docker compose up -d ward-server && sleep 5 && docker compose logs ward-server --no-color | grep -c "path=/v1/health"
```
Expected: a non-zero count — the health probes appear once the level is lowered.

- [ ] **Step 5: Confirm correlation on a real round trip**

Run:
```bash
make e2e
docker compose logs ward-server --no-color | grep "request " | tail -10
```
Expected: completion lines carrying `status`, `duration_ms`, `request_id`, and `device_id` on the authenticated snapshot routes. Pick one `request_id` and confirm it appears on both the completion line and any handler log from the same request.

- [ ] **Step 6: Confirm a bad level fails fast**

Run:
```bash
WARD_LOG_LEVEL=bogus WARD_DATABASE_URL=postgres://localhost/x WARD_S3_BUCKET=x go run ./cmd/ward-server; echo "exit=$?"
```
Expected: one `ERR load config` line naming `WARD_LOG_LEVEL` and `unknown name`, then `exit=1`. The server must not start.

- [ ] **Step 7: Tear down, format, and commit**

```bash
make down
gofmt -l .
go test -race ./...
git add cmd/ward-server internal/app
git commit -m "feat(server): wire the configured logger into startup"
```

---

## Verification Checklist

Run before opening a PR:

```bash
gofmt -l .
go build ./...
go test -race ./...
make up && make test && make e2e && make down
```

- [ ] `gofmt -l .` prints nothing
- [ ] `grep -rn "slog\." internal/server/*.go` prints nothing except `server.go`'s `*slog.Logger` field type and `middleware.go`'s level constants
- [ ] `WARD_LOG_LEVEL` unset produces no `/v1/health` request lines
- [ ] `WARD_LOG_LEVEL=debug` produces `/v1/health` request lines
- [ ] `WARD_LOG_LEVEL=bogus` exits 1 before serving
- [ ] A single `request_id` traces one request across the completion line and its handler logs
- [ ] `X-Request-Id` is echoed on every response

<!-- REUSE-IgnoreEnd -->
