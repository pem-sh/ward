# ward-server structured logging — design

**Date:** 2026-07-23
**Status:** Approved, ready for planning

## Problem

ward-server has 25 log statements and no logger. Every one of them calls the
package-level `log/slog` default, and nothing anywhere calls `slog.SetDefault`,
configures a handler, or sets a level. The consequences:

- **Format is the stdlib fallback.** `2009/11/10 23:00:00 INFO msg key=value` to
  stderr — a format nobody chose.
- **Level is pinned at Info.** `slog.Debug` is unreachable, and changing that
  needs a recompile. `internal/config` has no logging knobs at all.
- **Nothing correlates.** `slog.Error("load account", "error", err)` cannot be
  tied back to the request or device that caused it. A few sites pass
  `device_id` by hand; most pass nothing.
- **No request visibility.** `Routes()` returns a bare `http.ServeMux` with no
  wrapping, so there is no method, path, status, or latency anywhere. The only
  per-request output is a failure log.

We want a logger that is pleasant to read in a terminal, carries request-scoped
context so sub-loggers correlate, and takes its level from the environment.

## Approach

Keep `log/slog` as the API — all 25 call sites already speak it — and supply
the two things it is missing: a handler, and a way to carry a sub-logger.

- **Handler:** `github.com/lmittmann/tint`, a drop-in `slog.Handler` emitting
  `key=value` with a short timestamp and color on a TTY. It has **zero
  dependencies** (verified against its `go.mod` on the module proxy), so it
  costs nothing against "minimal". Deliberately not JSON: there is no log
  aggregator in this deployment, and the logs are read by a person in a
  terminal.
- **Propagation:** a `*slog.Logger` on the request context. Middleware derives
  the request's sub-logger; handlers retrieve it. No global mutable state, and
  the base logger is injected into `Server` the same way the store and blob
  store already are.
- **Level:** one `slog.Level` field in `Config`. `caarlos0/env` parses it
  natively through `encoding.TextUnmarshaler` (verified), so there is no custom
  parsing code and no addition to `validate()`.

Handler choice is decoupled from everything else here — it is one argument in
one constructor. Swapping tint for the stdlib `TextHandler`, or for JSON, is a
one-line change that touches no call site.

### Sample output

```
20:46:50.343 INF ward-server listening addr=[::]:8080
20:46:50.401 INF request method=POST path=/v1/snapshots status=201 duration_ms=42.108 request_id=9f1c2a30-5b4e-4c8a-9f21-6d0e7a3b1c55 device_id=dev_7f3a
20:46:50.900 WRN checksum mismatch request_id=3a7e88b1-01d4-4f7a-b2c9-8e5f0a1d4477 device_id=dev_7f3a snapshot_id=snap_91c stored_size=4096 claimed_size=4095
20:46:50.901 INF request method=POST path=/v1/snapshots/snap_91c/finalize status=400 duration_ms=8.223 request_id=3a7e88b1-01d4-4f7a-b2c9-8e5f0a1d4477 device_id=dev_7f3a
20:46:51.114 INF request method=POST path=/v1/signup status=200 duration_ms=61.902 request_id=c40b17de-9a52-4e13-8f6b-227ad9c0e831
```

The `/v1/health` probe logs nothing at the default level. See §4.

## Changes

### 1. `internal/logging` — new package

The entire public surface:

```go
// Package logging builds the server's logger and carries request-scoped
// sub-loggers on a context.
package logging

// New returns a logger writing key=value lines to w at the given level.
// Color is enabled only when w is a terminal, so piped output and test
// buffers stay plain and deterministic.
func New(w io.Writer, level slog.Level) *slog.Logger

// Into returns a copy of ctx carrying l.
func Into(ctx context.Context, l *slog.Logger) context.Context

// From returns the logger stored in ctx, or slog.Default() when ctx carries
// none. It never returns nil: a caller that loses the context still logs, it
// just loses correlation.
func From(ctx context.Context) *slog.Logger
```

`New` wraps `tint.NewTextHandler` with `TimeFormat: "15:04:05.000"` and derives
`NoColor` from the writer:

```go
noColor := true
if f, ok := w.(*os.File); ok {
    if fi, err := f.Stat(); err == nil {
        noColor = fi.Mode()&os.ModeCharDevice == 0
    }
}
```

A `*bytes.Buffer` is not an `*os.File`, so tests get uncolored output for free.

`Into`/`From` use an unexported `contextKey` type, matching the pattern already
in [`internal/server/auth.go`](../../internal/server/auth.go).

### 2. `internal/config` — one field

```go
// LogLevel is the minimum severity that reaches stderr.
LogLevel slog.Level `env:"WARD_LOG_LEVEL" envDefault:"info"`
```

That is the whole config diff. Verified behavior:

| `WARD_LOG_LEVEL` | Result |
| --- | --- |
| unset | `INFO` |
| `debug` | `DEBUG` |
| `WARN` | `WARN` (case-insensitive) |
| `Error` | `ERROR` |
| `bogus` | `Load()` fails: `parse error on field "LogLevel" of type "slog.Level": slog: level string "bogus": unknown name` |

An invalid level stops the process at startup, consistent with how every other
config error is handled.

### 3. Startup wiring

[`cmd/ward-server/main.go`](../../cmd/ward-server/main.go) installs a bootstrap
default as its first statement, so a config-load failure prints in the same
format as everything else:

```go
slog.SetDefault(logging.New(os.Stderr, slog.LevelInfo))
```

[`app.Run`](../../internal/app/app.go) then builds the configured logger,
promotes it to the default (so any stray library logging matches), and injects
it:

```go
logger := logging.New(os.Stderr, cfg.LogLevel)
slog.SetDefault(logger)
// …
logger.Info("ward-server listening", "addr", ln.Addr().String())
return serve(ctx, ln, server.New(st, blobs, logger).Routes())
```

`server.New` gains a third parameter. Existing construction sites in tests are
updated to pass a logger.

### 4. Request middleware

`Routes()` wraps the whole mux rather than individual handlers, so unrouted
paths and 404s are covered:

```go
func (s *Server) Routes() http.Handler {
    mux := http.NewServeMux()
    // … existing registrations, unchanged …
    return s.withRequestLogging(mux)
}
```

One struct carries the per-request mutable state. It is needed anyway to
capture the status code, so `deviceID` rides along rather than adding a second
mechanism:

```go
type requestScope struct {
    http.ResponseWriter
    status   int
    deviceID string
}

func (rs *requestScope) WriteHeader(code int) {
    rs.status = code
    rs.ResponseWriter.WriteHeader(code)
}
```

Initialized with `status: http.StatusOK` so a handler that writes a body
without calling `WriteHeader` reports 200. Two unexported helpers put it on the
context and read it back, mirroring `deviceFromContext`:

```go
func withScope(ctx context.Context, rs *requestScope) context.Context
func scopeFromContext(ctx context.Context) *requestScope
```

Embedding `http.ResponseWriter` drops optional interfaces (`Flusher`,
`Hijacker`, `io.ReaderFrom`). This is a conscious call: every route returns a
buffered JSON body, and downloads are presigned URLs the client fetches
directly from S3, so nothing in this API streams or hijacks. If that changes,
the wrapper needs the corresponding pass-through methods.

**Request ID.** Accept the client's `X-Request-Id` only when it parses as a
UUID; otherwise generate one. `uuid.Parse` accepts several textual forms, so
re-emitting `id.String()` normalizes them to one canonical shape in the logs:

```go
requestID := uuid.NewString()
if hdr := r.Header.Get("X-Request-Id"); hdr != "" {
    if id, err := uuid.Parse(hdr); err == nil {
        requestID = id.String()
    }
}
w.Header().Set("X-Request-Id", requestID)
```

The header is set before the handler runs, so it survives to the response
regardless of status. `github.com/google/uuid` is already a direct dependency.

**Flow.** Build the sub-logger, put it and the scope on the context, run the
handler, then emit the completion line:

```go
log := s.logger.With("request_id", requestID, "method", r.Method, "path", r.URL.Path)
scope := &requestScope{ResponseWriter: w, status: http.StatusOK}
ctx := logging.Into(withScope(r.Context(), scope), log)

start := time.Now()
next.ServeHTTP(scope, r.WithContext(ctx))

level := slog.LevelInfo
if r.URL.Path == healthPath {
    level = slog.LevelDebug
}

args := []any{
    "status", scope.status,
    "duration_ms", roundMillis(time.Since(start)),
}
// Unauthenticated routes (health, signup) and rejected credentials have no
// device. Omit the key rather than emitting device_id= with an empty value.
if scope.deviceID != "" {
    args = append(args, "device_id", scope.deviceID)
}
log.Log(ctx, level, "request", args...)
```

`healthPath` is the existing `/v1/health` route path, lifted to a constant so
the mux registration and the demotion check cannot drift apart.

`duration_ms` is milliseconds rounded to three decimals
(`math.Round(float64(d.Nanoseconds())/1e3) / 1e3`), so sub-millisecond requests
read as `0.412` rather than collapsing to `0`.

**Health demotion.** The compose healthcheck probes `/v1/health` every 2
seconds ([`docker-compose.yml`](../../docker-compose.yml)) — roughly 43,000
lines a day at Info. Demoting that one path to Debug keeps the default-level
log readable while `WARD_LOG_LEVEL=debug` still shows everything.

**Auth enrichment.** [`requireAuth`](../../internal/server/auth.go) currently
ends by putting the device on the context and calling the handler. That tail
becomes — one write so the completion line reports the device, one so every
subsequent handler log carries it:

```go
scopeFromContext(r.Context()).deviceID = dev.ID

ctx := context.WithValue(r.Context(), deviceContextKey, dev)
ctx = logging.Into(ctx, logging.From(ctx).With("device_id", dev.ID))
next(w, r.WithContext(ctx))
```

The three `slog` calls already inside `requireAuth` fire before the device is
known (or because verification failed), so they keep passing `device_id`
explicitly where they already do.

The write to `scope.deviceID` happens-before the middleware's read of it: both
run on the request goroutine, separated by the handler's return. No handler
forks a goroutine that logs.

### 5. Call-site migration

The 22 `slog.*` calls in `internal/server` become
`logging.From(r.Context()).*`. Messages and key/value pairs are unchanged —
only the receiver moves, so the diff is mechanical and reviewable.

`writeJSON` and `writeError` take `ctx context.Context` as a new first
parameter:

```go
func writeJSON(ctx context.Context, w http.ResponseWriter, status int, body any)
func writeError(ctx context.Context, w http.ResponseWriter, status int, code, message string)
```

Without this, `writeJSON`'s encode-failure log — the one case where the status
line is already committed and the error can only be logged — would be the sole
uncorrelated line in the server. Every call site already holds `r.Context()`,
so threading it is uniform. `unauthorized` and `writeSnapshotLookupError` take
`ctx` for the same reason.

Startup and shutdown logs in `main.go` and `app.go` stay on their concrete
logger; they are not request-scoped.

## Testing

Server tests assert on **`slog.Record` values, not rendered text.** A
`recordingHandler` added to `internal/server/fakes_test.go` captures records so
no assertion is coupled to tint's formatting:

```go
type recordingHandler struct {
    mu      sync.Mutex
    attrs   []slog.Attr
    records []slog.Record
}
```

| Package | Cases |
| --- | --- |
| `internal/logging` | Records at and above the level are written, below are dropped; `Into`/`From` round-trip; `From` on a bare context returns `slog.Default()`; attrs from `With` appear on records; a `*bytes.Buffer` writer produces no ANSI escapes |
| `internal/server` | Exactly one `request` record per call, carrying `method`, `path`, `status`, `duration_ms`, `request_id`; `/v1/health` records at `LevelDebug` and every other path at `LevelInfo`; a handler's own log carries the same `request_id` as the completion line; `device_id` is absent before auth and present after; a valid `X-Request-Id` is adopted and echoed, a malformed one is replaced by a generated UUID and still echoed; `status` reflects what the handler wrote |
| `internal/config` | Default is `info`; `debug` and mixed-case values parse; an unknown value makes `Load()` return an error |

The existing e2e round trip in `test/e2e` needs no changes; it exercises the
middleware implicitly.

## Out of scope

Deliberately excluded, to be added only when there is a reason:

- Panic-recovery middleware
- Log sampling or rate limiting
- File output and rotation — the process logs to stderr and the supervisor owns
  the rest
- OpenTelemetry trace/span IDs
- Redaction rules; no call site currently logs a credential, and the existing
  discipline of logging the error server-side while returning a coded envelope
  to the client is preserved as-is
