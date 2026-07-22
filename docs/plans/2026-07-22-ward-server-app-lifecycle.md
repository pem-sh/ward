# ward-server App Lifecycle Refactor Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move ward-server's startup and lifecycle logic out of `func main` into a testable `internal/app` package, make the HTTP handlers depend on interfaces so they can be tested with fakes, and add graceful shutdown.

**Architecture:** `internal/server` stops depending on `*store.Store` / `*blob.Store` and depends on two consumer-side interfaces instead, so handler tests pass fakes with no Postgres or S3. A new `internal/app` package becomes the composition root: `app.Run(ctx, cfg)` migrates, opens the store and blob store, builds the handler, binds a listener, and serves until the context is cancelled — returning errors rather than calling `os.Exit`. `cmd/ward-server/main.go` shrinks to signal handling, config loading, and one call to `app.Run`.

**Tech Stack:** Go 1.25.7, standard library only for this change (`net/http`, `net`, `context`, `os/signal`, `log/slog`). Existing deps: pgx, goose, aws-sdk-go-v2, caarlos0/env.

**Spec:** `docs/specs/2026-07-22-ward-server-app-lifecycle-design.md`

## Global Constraints

- Module path is `github.com/pem-sh/ward`. All internal imports use that prefix.
- Go 1.25.7 (`go.mod`). Routing uses the stdlib `net/http` mux with method patterns (`"GET /v1/health"`) and `r.PathValue`.
- No new third-party dependencies. No dependency-injection framework.
- No changes to handler behavior, route paths, status codes, or the JSON wire format. This is a structural refactor; the e2e round trip must still pass unchanged.
- Errors are wrapped with a package prefix, matching the existing style: `fmt.Errorf("store: open postgres: %w", err)` → new code uses `app: ...`.
- Logging is `log/slog` at package level (`slog.Error`, `slog.Info`), not an injected logger.
- Tests are standard-library `testing`. No assertion libraries. Existing style uses `t.Fatalf("x = %d, want %d", got, want)`.
- Run the full suite with `make test`, which sets `WARD_TEST_DATABASE_URL` and `WARD_TEST_S3_ENDPOINT`. Tests added by this plan must pass **without** those services running; use `go test ./internal/server/ ./internal/app/` while iterating.

---

### Task 1: Server depends on Store and BlobStore interfaces

Replace the concrete `*store.Store` / `*blob.Store` fields on `Server` with interfaces, and prove the seam works by testing three handlers with fakes and no database.

**Files:**
- Create: `internal/server/deps.go`
- Create: `internal/server/fakes_test.go`
- Create: `internal/server/snapshots_test.go`
- Modify: `internal/server/server.go:13-22` (the `Server` struct and `New`)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces:
  - `server.Store` — interface with methods `AccountByID`, `DeviceByTokenID`, `TouchDevice`, `CreateAccountWithDevice`, `CreateSnapshot`, `SetSnapshotObjectKey`, `SnapshotByID`, `CommitSnapshot`, `ListSnapshots`.
  - `server.BlobStore` — interface with methods `Verify`, `PresignPut`, `PresignGet`.
  - `server.New(st Store, blobs BlobStore) *Server` — signature changes from concrete pointers to these interfaces. Task 3 calls it with `*store.Store` and `*blob.Store`, which satisfy them implicitly.

- [ ] **Step 1: Write the fakes**

These are test-only doubles with function fields, so each test sets only the methods it expects to be called. A method whose field is nil panics — an unexpected call should be loud, not a silent zero value.

Create `internal/server/fakes_test.go`:

```go
package server

import (
	"context"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// fakeStore implements Store. Each test assigns only the funcs it expects to
// be called; any other call panics rather than returning a silent zero value.
type fakeStore struct {
	accountByID             func(ctx context.Context, id string) (store.Account, error)
	deviceByTokenID         func(ctx context.Context, tokenID string) (store.Device, error)
	touchDevice             func(ctx context.Context, deviceID string) error
	createAccountWithDevice func(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error)
	createSnapshot          func(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error)
	setSnapshotObjectKey    func(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error)
	snapshotByID            func(ctx context.Context, id, deviceID string) (store.Snapshot, error)
	commitSnapshot          func(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error)
	listSnapshots           func(ctx context.Context, deviceID string) ([]store.Snapshot, error)
}

func (f *fakeStore) AccountByID(ctx context.Context, id string) (store.Account, error) {
	if f.accountByID == nil {
		panic("fakeStore: unexpected call to AccountByID")
	}
	return f.accountByID(ctx, id)
}

func (f *fakeStore) DeviceByTokenID(ctx context.Context, tokenID string) (store.Device, error) {
	if f.deviceByTokenID == nil {
		panic("fakeStore: unexpected call to DeviceByTokenID")
	}
	return f.deviceByTokenID(ctx, tokenID)
}

func (f *fakeStore) TouchDevice(ctx context.Context, deviceID string) error {
	if f.touchDevice == nil {
		panic("fakeStore: unexpected call to TouchDevice")
	}
	return f.touchDevice(ctx, deviceID)
}

func (f *fakeStore) CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (store.Account, store.Device, error) {
	if f.createAccountWithDevice == nil {
		panic("fakeStore: unexpected call to CreateAccountWithDevice")
	}
	return f.createAccountWithDevice(ctx, email, deviceName, tokenID, credentialHash, provisionedVia)
}

func (f *fakeStore) CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (store.Snapshot, error) {
	if f.createSnapshot == nil {
		panic("fakeStore: unexpected call to CreateSnapshot")
	}
	return f.createSnapshot(ctx, deviceID, sourcePath, objectKey)
}

func (f *fakeStore) SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (store.Snapshot, error) {
	if f.setSnapshotObjectKey == nil {
		panic("fakeStore: unexpected call to SetSnapshotObjectKey")
	}
	return f.setSnapshotObjectKey(ctx, id, deviceID, objectKey)
}

func (f *fakeStore) SnapshotByID(ctx context.Context, id, deviceID string) (store.Snapshot, error) {
	if f.snapshotByID == nil {
		panic("fakeStore: unexpected call to SnapshotByID")
	}
	return f.snapshotByID(ctx, id, deviceID)
}

func (f *fakeStore) CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (store.Snapshot, error) {
	if f.commitSnapshot == nil {
		panic("fakeStore: unexpected call to CommitSnapshot")
	}
	return f.commitSnapshot(ctx, id, deviceID, sizeBytes, checksum, objectVersionID, immutableUntil)
}

func (f *fakeStore) ListSnapshots(ctx context.Context, deviceID string) ([]store.Snapshot, error) {
	if f.listSnapshots == nil {
		panic("fakeStore: unexpected call to ListSnapshots")
	}
	return f.listSnapshots(ctx, deviceID)
}

// fakeBlobs implements BlobStore under the same rules as fakeStore.
type fakeBlobs struct {
	verify     func(ctx context.Context, key string) (int64, string, string, error)
	presignPut func(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	presignGet func(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error)
}

func (f *fakeBlobs) Verify(ctx context.Context, key string) (int64, string, string, error) {
	if f.verify == nil {
		panic("fakeBlobs: unexpected call to Verify")
	}
	return f.verify(ctx, key)
}

func (f *fakeBlobs) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if f.presignPut == nil {
		panic("fakeBlobs: unexpected call to PresignPut")
	}
	return f.presignPut(ctx, key, ttl)
}

func (f *fakeBlobs) PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error) {
	if f.presignGet == nil {
		panic("fakeBlobs: unexpected call to PresignGet")
	}
	return f.presignGet(ctx, key, versionID, ttl)
}
```

- [ ] **Step 2: Write the failing handler tests**

`handleListSnapshots` and `handleDownloadSnapshot` read the caller's device via `deviceFromContext`, which panics unless the request context carries one. These tests are in-package, so they build that context directly instead of going through `requireAuth` (which would need a real credential hash).

Create `internal/server/snapshots_test.go`:

```go
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// withDevice returns a request carrying an authenticated device, as requireAuth
// would have set it.
func withDevice(r *http.Request, dev store.Device) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), deviceContextKey, dev))
}

func testDevice() store.Device {
	return store.Device{ID: "dev-1", AccountID: "acct-1", Name: "laptop"}
}

func TestHandleListSnapshotsReturnsStoredSnapshots(t *testing.T) {
	st := &fakeStore{
		listSnapshots: func(_ context.Context, deviceID string) ([]store.Snapshot, error) {
			if deviceID != "dev-1" {
				t.Errorf("deviceID = %q, want %q", deviceID, "dev-1")
			}
			return []store.Snapshot{
				{ID: "snap-1", SourcePath: "/a.txt", SizeBytes: 10, Checksum: "aa", State: "committed"},
				{ID: "snap-2", SourcePath: "/b.txt", SizeBytes: 20, Checksum: "bb", State: "pending"},
			}, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil), testDevice())

	New(st, nil).handleListSnapshots(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body struct {
		Snapshots []snapshotResponse `json:"snapshots"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Snapshots) != 2 {
		t.Fatalf("snapshots = %d, want 2", len(body.Snapshots))
	}
	if body.Snapshots[0].SnapshotID != "snap-1" {
		t.Fatalf("first snapshot id = %q, want %q", body.Snapshots[0].SnapshotID, "snap-1")
	}
}

func TestHandleDownloadSnapshotPresignsCommittedSnapshot(t *testing.T) {
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	st := &fakeStore{
		snapshotByID: func(_ context.Context, id, deviceID string) (store.Snapshot, error) {
			if id != "snap-1" || deviceID != "dev-1" {
				t.Errorf("SnapshotByID(%q, %q), want (%q, %q)", id, deviceID, "snap-1", "dev-1")
			}
			return store.Snapshot{
				ID:              "snap-1",
				State:           "committed",
				ObjectKey:       "acct-1/dev-1/snap-1.tar.zst",
				ObjectVersionID: "v1",
			}, nil
		},
	}
	blobs := &fakeBlobs{
		presignGet: func(_ context.Context, key, versionID string, _ time.Duration) (string, time.Time, error) {
			if key != "acct-1/dev-1/snap-1.tar.zst" {
				t.Errorf("key = %q, want %q", key, "acct-1/dev-1/snap-1.tar.zst")
			}
			if versionID != "v1" {
				t.Errorf("versionID = %q, want %q", versionID, "v1")
			}
			return "https://example.test/download", expires, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots/snap-1/download", nil), testDevice())
	req.SetPathValue("id", "snap-1")

	New(st, blobs).handleDownloadSnapshot(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body downloadResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.DownloadURL != "https://example.test/download" {
		t.Fatalf("download_url = %q, want %q", body.DownloadURL, "https://example.test/download")
	}
}

// An uncommitted snapshot must be rejected before any presigned URL is minted.
// fakeBlobs has no funcs set, so any call to it panics and fails this test.
func TestHandleDownloadSnapshotRejectsUncommitted(t *testing.T) {
	st := &fakeStore{
		snapshotByID: func(context.Context, string, string) (store.Snapshot, error) {
			return store.Snapshot{ID: "snap-1", State: "pending"}, nil
		},
	}

	rec := httptest.NewRecorder()
	req := withDevice(httptest.NewRequest(http.MethodGet, "/v1/snapshots/snap-1/download", nil), testDevice())
	req.SetPathValue("id", "snap-1")

	New(st, &fakeBlobs{}).handleDownloadSnapshot(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/server/ -run 'TestHandleListSnapshots|TestHandleDownloadSnapshot' -v`

Expected: FAIL to **compile**, with errors like `cannot use st (variable of type *fakeStore) as *store.Store value in argument to New`. That is the point: `New` takes concrete types today.

- [ ] **Step 4: Define the interfaces**

Create `internal/server/deps.go`:

```go
package server

import (
	"context"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

// Store is the persistence surface the HTTP handlers use. It is declared here,
// at the consumer, rather than in the store package: it names exactly what the
// handlers call and nothing more, which is what lets tests substitute a fake.
// *store.Store satisfies it implicitly.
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

// BlobStore is the object-store surface the HTTP handlers use.
// *blob.Store satisfies it implicitly.
type BlobStore interface {
	// Verify reports the stored object's size, SHA-256 and version id.
	Verify(ctx context.Context, key string) (int64, string, string, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error)
}
```

- [ ] **Step 5: Switch Server over to the interfaces**

In `internal/server/server.go`, replace the struct and constructor (lines 13-22). Also drop the now-unused `blob` import from that file's import block; `store` is no longer referenced there either, so remove both:

```go
// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store Store
	blobs BlobStore
}

// New builds a Server over the given store and object store.
func New(st Store, blobs BlobStore) *Server {
	return &Server{store: st, blobs: blobs}
}
```

The resulting import block in `internal/server/server.go` is:

```go
import (
	"encoding/json"
	"log/slog"
	"net/http"
)
```

No handler code changes: every call site (`s.store.CreateSnapshot(...)`, `s.blobs.PresignPut(...)`) has the same method set.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `go test ./internal/server/ -v`

Expected: PASS, including the pre-existing `TestHealthReturnsOK` and `TestRequireAuthRejectsBadCredentials`. Those call `New(nil, nil)`, which still compiles — an untyped `nil` is assignable to an interface.

- [ ] **Step 7: Verify the whole module still builds**

Run: `go build ./...`

Expected: success. `cmd/ward-server/main.go` still calls `server.New(st, blobs)` with `*store.Store` and `*blob.Store`; both satisfy the new interfaces implicitly, so it compiles unchanged.

- [ ] **Step 8: Commit**

```bash
git add internal/server/deps.go internal/server/server.go internal/server/fakes_test.go internal/server/snapshots_test.go
git commit -m "refactor(server): depend on Store and BlobStore interfaces"
```

---

### Task 2: The serve helper with graceful shutdown

Add the `internal/app` package with the one piece of lifecycle behavior worth unit-testing: serve until cancelled, then shut down gracefully without dropping an in-flight request.

**Files:**
- Create: `internal/app/serve.go`
- Create: `internal/app/serve_test.go`

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces: `func serve(ctx context.Context, ln net.Listener, h http.Handler) error` — unexported, used by `app.Run` in Task 3. Returns nil on a clean shutdown; returns a wrapped error if `http.Server.Serve` fails for any reason other than `http.ErrServerClosed`, or if `Shutdown` exceeds `shutdownTimeout`.

- [ ] **Step 1: Write the failing tests**

Two behaviors. First, cancelling the context must not kill a request that is already being handled — that is what "graceful" means. Second, if `Serve` fails immediately, `serve` must return that error rather than blocking forever on `ctx.Done()`.

The first test coordinates with channels rather than sleeps: the handler signals it has started, the test cancels the context, and only then does the handler return. If shutdown were abrupt, the client would get a connection error instead of a 200.

Create `internal/app/serve_test.go`:

```go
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
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/app/ -v`

Expected: FAIL to build, with `undefined: serve`.

- [ ] **Step 3: Implement serve**

Create `internal/app/serve.go`:

```go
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
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/app/ -race -v`

Expected: PASS for both tests, with no race warnings.

- [ ] **Step 5: Commit**

```bash
git add internal/app/serve.go internal/app/serve_test.go
git commit -m "feat(app): add serve helper with graceful shutdown"
```

---

### Task 3: app.Run composition root and a thin main

Move the wiring out of `main` into `app.Run`, and reduce `main` to signal handling, config loading, and one call.

**Files:**
- Create: `internal/app/app.go`
- Create: `internal/app/app_test.go`
- Modify: `cmd/ward-server/main.go` (replace the whole file)

**Interfaces:**
- Consumes: `serve(ctx context.Context, ln net.Listener, h http.Handler) error` from Task 2; `server.New(st Store, blobs BlobStore) *Server` from Task 1.
- Produces: `func Run(ctx context.Context, cfg *config.Config) error` — exported, called by `main`. Returns nil after a clean shutdown, a wrapped error on any startup or serve failure. Never calls `os.Exit`.

- [ ] **Step 1: Write the failing test**

`Run` is the composition root, so most of it is real infrastructure that the e2e round trip covers. The one thing worth asserting here is the property the old `main` could not have: a startup failure comes back as an error instead of exiting the process — and comes back promptly rather than hanging.

Port 1 on loopback refuses connections immediately, so this needs no database and stays fast.

Create `internal/app/app_test.go`:

```go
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
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/app/ -run TestRunReturnsError -v`

Expected: FAIL to build, with `undefined: Run`.

- [ ] **Step 3: Implement Run**

Create `internal/app/app.go`:

```go
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"github.com/pem-sh/ward/internal/blob"
	"github.com/pem-sh/ward/internal/config"
	"github.com/pem-sh/ward/internal/server"
	"github.com/pem-sh/ward/internal/store"
)

// Run wires the server's dependencies and serves until ctx is cancelled.
//
// It returns nil after a clean shutdown and an error if any startup step or
// the server itself fails. Run never calls os.Exit — the caller decides what a
// failure means.
func Run(ctx context.Context, cfg *config.Config) error {
	// Migrations run before the pool opens. They take an advisory lock and
	// use their own connection, and nothing should serve traffic until the
	// schema they expect actually exists.
	if err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("app: migrate: %w", err)
	}

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("app: open store: %w", err)
	}
	defer st.Close()

	blobs, err := blob.New(ctx, cfg.BlobConfig())
	if err != nil {
		return fmt.Errorf("app: open blob store: %w", err)
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("app: listen on %s: %w", cfg.ListenAddr, err)
	}

	slog.Info("ward-server listening", "addr", ln.Addr().String())
	return serve(ctx, ln, server.New(st, blobs).Routes())
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/app/ -race -v`

Expected: PASS. `TestRunReturnsErrorWhenDatabaseIsUnreachable` should finish in well under a second — the connection to port 1 is refused rather than timing out.

- [ ] **Step 5: Replace main**

Overwrite `cmd/ward-server/main.go` with:

```go
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/pem-sh/ward/internal/app"
	"github.com/pem-sh/ward/internal/config"
)

func main() {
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
```

- [ ] **Step 6: Verify the module builds and vets clean**

Run: `go build ./... && go vet ./...`

Expected: both succeed with no output.

- [ ] **Step 7: Run the full unit suite**

Run: `go test ./internal/... ./cmd/...`

Expected: PASS or `no test files` for every package. Packages whose tests need real services (`internal/store`, `internal/blob`) skip themselves when `WARD_TEST_DATABASE_URL` / `WARD_TEST_S3_ENDPOINT` are unset; if any of those fail instead of skipping, that is pre-existing behavior — run them via `make test` with docker compose up.

- [ ] **Step 8: Commit**

```bash
git add internal/app/app.go internal/app/app_test.go cmd/ward-server/main.go
git commit -m "refactor(server): move startup wiring into internal/app"
```

---

### Task 4: Verify the round trip and graceful shutdown end to end

The refactor's contract is "nothing observable changed, plus shutdown is now graceful." Prove both against the real stack.

**Files:**
- No source changes expected. If `make e2e` fails, fix the cause in the files from Tasks 1-3.

**Interfaces:**
- Consumes: everything from Tasks 1-3.
- Produces: nothing.

- [ ] **Step 1: Bring the stack up and run the e2e round trip**

Run: `make e2e`

Expected: `TestSignupBackupRestoreRoundTrip` PASSES, unchanged. This exercises the real wiring `app.Run` now owns — migrations, Postgres, S3, presigned URLs — which the unit tests deliberately do not cover.

- [ ] **Step 2: Run the full suite against the live stack**

Run: `make test`

Expected: PASS across all packages, including the `internal/store` and `internal/blob` integration tests.

- [ ] **Step 3: Verify graceful shutdown by hand**

The unit test proves `serve`'s behavior; this confirms the signal path through `main` that no test covers.

These values mirror the `ward-server` service in `docker-compose.yml`, rewritten for a host process: the endpoints use `localhost` rather than the compose service names, and the listen address is `127.0.0.1:8099` because `make e2e` already has compose's own ward-server bound to 8080.

Run the built binary rather than `go run`: `go run` sits between your shell and the process and reports its own exit status, which is exactly what this step is trying to observe.

```bash
go build -o bin/ward-server ./cmd/ward-server
```

```bash
WARD_LISTEN_ADDR="127.0.0.1:8099" \
WARD_DATABASE_URL="postgres://ward:ward@localhost:5432/ward?sslmode=disable" \
WARD_S3_ENDPOINT="http://localhost:8333" \
WARD_S3_PRESIGN_ENDPOINT="http://localhost:8333" \
WARD_S3_REGION="us-east-1" \
WARD_S3_BUCKET="ward-snapshots" \
WARD_S3_ACCESS_KEY_ID="wardlocal" \
WARD_S3_SECRET_ACCESS_KEY="wardlocalsecret" \
./bin/ward-server
```

Expected: it logs `ward-server listening addr=127.0.0.1:8099`. Press Ctrl-C once: the process exits **cleanly** with no `server exited` error line. Before this change, Ctrl-C killed it outright.

Confirm the exit status immediately after it returns to the prompt:

```bash
echo $?
```

Expected: `0`.

- [ ] **Step 4: Commit any fixes**

Only if Steps 1-3 required changes:

```bash
git add -A
git commit -m "fix(app): <what the e2e run turned up>"
```

---

## Done

The refactor is complete when:

- `cmd/ward-server/main.go` contains only signal handling, `config.Load`, and `app.Run` — no store, blob, or HTTP wiring.
- `internal/server` handlers are covered by tests that use fakes and need no Postgres or S3.
- `serve`'s graceful shutdown is covered by a test that proves an in-flight request completes.
- `make e2e` and `make test` pass, and Ctrl-C exits the server with status 0.
