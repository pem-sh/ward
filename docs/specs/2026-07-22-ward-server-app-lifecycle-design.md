# ward-server app lifecycle refactor — design

**Date:** 2026-07-22
**Status:** Approved, ready for planning

## Problem

`cmd/ward-server/main.go` holds all of the server's startup and lifecycle
logic: run migrations, open the store, open the blob store, build the HTTP
handler, and serve. It has five `os.Exit(1)` call sites, no graceful shutdown,
and no signal handling. Because the logic lives in `func main`, none of it is
reachable from a test — the ordering, error propagation, and (soon) shutdown
behavior can only be exercised by running the whole binary.

We want that logic in a package that can be unit-tested, with the request-
handling seam mockable so handler logic can be tested without real Postgres or
S3.

## Approach

A hybrid grounded in mainstream Go practice (composition root + "accept
interfaces, return structs"):

- The **wiring/lifecycle** (migrate → open → serve → shutdown) moves into a new
  `internal/app` package as a `Run` composition root. `main` shrinks to a few
  lines.
- The **request-handling seam** — what the HTTP handlers call on the store and
  blob store — becomes consumer-side interfaces in `internal/server`, so
  handler tests pass fakes.
- Real-infra construction (`store.Open`, `blob.New`, `store.Migrate`) stays
  **concrete** inside `Run`. We deliberately do not hide Postgres/S3 behind
  interfaces just to unit-test the wiring; that path is covered by the existing
  e2e round trip. The unit-testable lifecycle behavior is isolated into a small
  `serve` helper instead.

This adds graceful shutdown and signal handling as part of the move (an
explicit scope decision), so the lifecycle becomes real behavior worth testing.

## Changes

### `internal/server` — depend on interfaces

Define two consumer-side interfaces in the server package, satisfied implicitly
by `*store.Store` and `*blob.Store` (no changes to those concrete types):

```go
// Store is the persistence surface the handlers use.
type Store interface {
    AccountByID(ctx context.Context, id string) (store.Account, error)
    DeviceByTokenID(ctx context.Context, tokenID string) (store.Device, error)
    TouchDevice(ctx context.Context, deviceID string) error
    CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error)
    CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error)
    SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error)
    SnapshotByID(ctx context.Context, id, deviceID string) (store.Snapshot, error)
    CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error)
    ListSnapshots(ctx context.Context, deviceID string) ([]store.Snapshot, error)
}

// BlobStore is the object-store surface the handlers use.
type BlobStore interface {
    Verify(ctx context.Context, key string) (int64, string, string, error)
    PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
    PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error)
}
```

The `Server` struct's fields change from `*store.Store` / `*blob.Store` to
`Store` / `BlobStore`. `New` takes the interface types. Handler code is
untouched — the method calls are identical. The interface method sets are the
exact set the handlers call today (`AccountByID`, `DeviceByTokenID`,
`TouchDevice`, `CreateAccountWithDevice`, `CreateSnapshot`,
`SetSnapshotObjectKey`, `SnapshotByID`, `CommitSnapshot`, `ListSnapshots`;
`Verify`, `PresignPut`, `PresignGet`); if a future handler needs a new method,
it is added to the interface then.

The existing `New(nil, nil)` health test keeps working because `nil` satisfies
an interface.

### `internal/app` — composition root + lifecycle

New package `internal/app` with:

```go
// Run wires the server's dependencies and serves until ctx is cancelled.
// It returns nil on a clean shutdown and an error if any startup step or the
// server itself fails. Run never calls os.Exit; the caller decides.
func Run(ctx context.Context, cfg *config.Config) error
```

`Run` performs, in order:

1. `store.Migrate(ctx, cfg.DatabaseURL)` — before the pool opens, as today.
2. `store.Open(ctx, cfg.DatabaseURL)`, `defer st.Close()`.
3. `blob.New(ctx, cfg.BlobConfig())`.
4. `server.New(st, blobs).Routes()` to build the handler.
5. `net.Listen("tcp", cfg.ListenAddr)` to bind.
6. `serve(ctx, ln, handler)`.

Each step wraps its error with context and returns it (no `os.Exit`). Startup
`slog.Info("ward-server listening", ...)` is preserved.

A small, unit-testable helper carries the lifecycle:

```go
// serve runs h on ln until ctx is cancelled, then shuts the server down
// gracefully within a bounded timeout. It returns nil on a clean shutdown.
func serve(ctx context.Context, ln net.Listener, h http.Handler) error
```

`serve` takes an already-bound `net.Listener` rather than an address. That is
what makes the graceful-shutdown behavior genuinely testable: a test binds
`127.0.0.1:0`, reads the real port off `ln.Addr()`, issues a live request, and
asserts an in-flight request completes while shutdown is underway. Binding
(`net.Listen(cfg.ListenAddr)`) therefore happens in `Run`, and a bind failure
is a `Run` error.

`serve` starts `http.Server.Serve(ln)` in a goroutine and selects on both the
serve error and `ctx.Done()` — selecting on both matters, because waiting only
on `ctx.Done()` would hang forever if `Serve` failed immediately. On
cancellation it calls `Shutdown` with a bounded timeout (10s). A `Serve` error
that is not `http.ErrServerClosed` is returned; a clean shutdown returns nil.

### `cmd/ward-server/main.go` — thin

```go
func main() {
    ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer cancel()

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
```

`signal.NotifyContext` cancels `ctx` on SIGINT/SIGTERM, which flows into `serve`
and triggers graceful shutdown.

## Testing

- **`internal/server` handler tests:** add fakes implementing `Store` and
  `BlobStore`. Cover a representative authenticated handler (e.g. a snapshot
  handler) driven entirely by fakes — proving the seam removes the Postgres/S3
  dependency. Existing tests (including the `New(nil, nil)` health test) stay
  green.
- **`internal/app` lifecycle tests:** using a `127.0.0.1:0` listener and no
  Postgres or S3 —
  - an in-flight request completes and `serve` returns nil when the context is
    cancelled mid-request (graceful shutdown);
  - `serve` returns the underlying error, rather than hanging, when `Serve`
    fails.
  - `Run` returns a startup error (rather than exiting or hanging) when the
    database is unreachable. `Run` is not otherwise unit-tested against real
    infra; the e2e round trip covers the full wiring.

## Non-goals

- No interfaces around `store.Open`, `blob.New`, or `store.Migrate`. Real-infra
  construction stays concrete in `Run`; the e2e round trip covers it.
- No change to handler behavior, routes, or the wire API.
- No dependency-injection framework (Wire/Dig). Manual composition in `Run`.

## References

- Mat Ryer, "How I write HTTP services in Go after 13 years" (Grafana) — the
  `run(ctx, ...)` composition-root shape and graceful shutdown via
  `signal.NotifyContext`.
- "Accept interfaces, return structs" — consumer-side interfaces satisfied
  implicitly, fakes in tests.
