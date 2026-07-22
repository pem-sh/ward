# P1 Walking Skeleton Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Prove the full ward round trip end to end — `ward signup` issues a real credential, `ward backup ./foo.txt` lands bytes in object storage, `ward restore` brings them back byte-identical.

**Architecture:** A Go monolith (`ward-server`) over Postgres and an S3-compatible store, plus a Go CLI (`ward`). Uploads never pass through the server: the client asks for a presigned PUT, uploads directly, then calls finalize, at which point the server independently re-reads the object and verifies its size and SHA-256 before committing the row. Authentication is real from the first commit — a 256-bit machine credential, argon2id-hashed server-side, presented as a bearer token.

**Tech Stack:** Go 1.26, Postgres 18, SeaweedFS 4.40, `net/http` stdlib routing, `pgx/v5` used natively via `pgxpool`, goose (migrations), aws-sdk-go-v2 (S3), klauspost/compress (zstd), cobra (CLI), `golang.org/x/crypto/argon2`.

**Risk to watch, at Task 2 and Task 6.** The local object store is SeaweedFS because MinIO's community repository was archived read-only on 2026-04-25 and Garage does not implement bucket versioning. SeaweedFS is the remaining self-hostable candidate, but its presigned-URL handling has open bug reports (seaweedfs#6635), and presigned URLs are the exact mechanism P1 is built on. Task 6 is the gate — it exercises presigned PUT and GET directly, before any of the client work depends on them. If it fails there, the fallback is a real Backblaze B2 bucket via `WARD_S3_*` (the `blob` package is backend-agnostic, so this is a config change, not a code change), and the Compose story becomes a beta problem rather than a P1 blocker. Do not discover this at Task 13.

## Global Constraints

- Module path is `github.com/pem-sh/ward`. All imports use it.
- **Database access is pgx-native.** Queries go through `*pgxpool.Pool`, not `database/sql`. Postgres is the only database ward will ever target, so the `database/sql` abstraction buys nothing and costs real Postgres type handling — jsonb, arrays, and `SendBatch` all matter by P2, when `manifest_jsonb` arrives.
- **`database/sql` appears exactly once**, in `store.Migrate`. goose is driver-agnostic by design and takes a `*sql.DB`, with no pgxpool path. So migrations open a throwaway `*sql.DB` through the pgx stdlib adapter, run, and close it. If you find `database/sql` anywhere else, it is a mistake.
- **Every query lives in its own file** under `internal/store/queries/`, embedded into a string constant with a single-file `//go:embed`. A missing file is then a compile error rather than a runtime one.
- **Queries use named parameters** — `@account_id` in the SQL, `pgx.NamedArgs{"account_id": id}` at the call site. Positional `$1` placeholders drift silently when a query gains a column; named ones do not.
- **Rows are scanned with `pgx.RowToStructByName`.** It matches column names to field names without stripping underscores, so every scanned struct field carries a `db:"..."` tag, and every computed column carries an `AS` alias — `coalesce(size_bytes, 0)` comes back named `coalesce` without one.
- The toolchain is Go 1.26.5. Method-based routing (`mux.HandleFunc("POST /v1/signup", ...)`) requires ≥1.22, so 1.26 is comfortably above the floor. Whatever `go mod init` writes into go.mod must match the `golang:` tag in the Dockerfile (Task 13) — a build image older than the go.mod directive fails the container build.
- All filenames are lowercase, per the repo's CLAUDE.md.
- Conventional commits (`feat:`, `test:`, `chore:`, `docs:`) on every commit.
- No heavy logic in HTTP handlers or cobra commands. They parse input, call a package, format output. Logic lives in `internal/` packages with unit tests.
- Never store derived state. `size_bytes` and `checksum` are measured facts about a stored object, not derived values — they are fine. Anything computable from another column is not.
- Errors wrap with `%w` and are prefixed with the package name: `fmt.Errorf("credential: read random: %w", err)`.
- P1 has **no** `targets` table. Snapshots hang directly off `devices` with a `source_path` column. P2 introduces targets and migrates. Do not add a targets table here.
- Object keys are `{account_id}/{device_id}/{snapshot_id}.tar.zst`. This deviates from DESIGN.md §7 (`{account_id}/{target_id}/...`) because targets do not exist yet; P2 reconciles it.

## File Structure

| Path | Responsibility |
|---|---|
| `cmd/ward-server/main.go` | Server entrypoint: read env, wire deps, listen. |
| `cmd/ward/main.go` | CLI entrypoint: delegate to `internal/cli`. |
| `internal/server/server.go` | Router, shared deps, JSON write helpers. |
| `internal/server/signup.go` | `POST /v1/signup`. |
| `internal/server/auth.go` | Bearer middleware, request-context device/account. |
| `internal/server/account.go` | `GET /v1/account`. |
| `internal/server/snapshots.go` | Snapshot begin / finalize / list / download. |
| `internal/store/store.go` | pgxpool connection, migration runner. |
| `internal/store/query.go` | Generic `queryOne` / `queryAll` scanning helpers. |
| `internal/store/accounts.go` | Account + device queries. |
| `internal/store/snapshots.go` | Snapshot queries. |
| `internal/store/queries/*.sql` | One SQL statement per file, embedded. |
| `internal/store/migrations/*.sql` | goose migrations. |
| `internal/credential/credential.go` | Generate, parse, argon2id hash + verify. |
| `internal/blob/blob.go` | S3 presigning and server-side object verification. |
| `internal/archive/archive.go` | tar.zst pack/unpack. |
| `internal/clientconfig/clientconfig.go` | Credential + server URL on disk, env precedence. |
| `internal/client/client.go` | Typed HTTP client for the ward API. |
| `internal/cli/*.go` | cobra commands: root, signup, backup, restore. |
| `test/e2e/roundtrip_test.go` | The end-to-end proof. |
| `docker-compose.yml`, `Dockerfile`, `Makefile` | Local stack. |

---

## Task 1: Repo skeleton and health endpoint

**Files:**
- Create: `go.mod`, `internal/server/server.go`, `internal/server/server_test.go`, `cmd/ward-server/main.go`, `.gitignore`

**Interfaces:**
- Consumes: nothing.
- Produces: `server.New() *Server`, `(*Server).Routes() http.Handler`, and two unexported helpers used by every later handler: `writeJSON(w http.ResponseWriter, status int, body any)` and `writeError(w http.ResponseWriter, status int, code, message string)`.

- [ ] **Step 1: Confirm the Go toolchain**

```bash
go version
```

Expected: `go version go1.26.5` or newer. Anything below 1.22 cannot compile this plan's routing.

- [ ] **Step 2: Initialize the module**

```bash
go mod init github.com/pem-sh/ward
```

- [ ] **Step 3: Write `.gitignore`**

```
/bin/
.env
```

- [ ] **Step 4: Write the failing test**

Create `internal/server/server_test.go`:

```go
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthReturnsOK(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)

	New().Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status field = %q, want %q", body["status"], "ok")
	}
}
```

- [ ] **Step 5: Run it and confirm it fails**

```bash
go test ./internal/server/ -run TestHealthReturnsOK -v
```

Expected: FAIL — `undefined: New`.

- [ ] **Step 6: Write the implementation**

Create `internal/server/server.go`:

```go
// Package server implements the ward HTTP API.
package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Server holds the dependencies shared by every HTTP handler.
type Server struct{}

// New builds a Server. Later tasks add dependencies as parameters.
func New() *Server {
	return &Server{}
}

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// writeJSON serializes body as the response. Encoding failures are logged
// rather than returned: the status line is already committed by then.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write json response", "error", err)
	}
}

// writeError emits the P1 error envelope. P7 extends this shape with
// "hint" and "retryable"; the nesting under "error" exists now so that
// addition stays additive.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
```

- [ ] **Step 7: Run it and confirm it passes**

```bash
go test ./internal/server/ -run TestHealthReturnsOK -v
```

Expected: PASS.

- [ ] **Step 8: Write the server entrypoint**

Create `cmd/ward-server/main.go`:

```go
package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/server"
)

func main() {
	addr := os.Getenv("WARD_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	slog.Info("ward-server listening", "addr", addr)
	if err := http.ListenAndServe(addr, server.New().Routes()); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
```

- [ ] **Step 9: Verify it runs**

```bash
go run ./cmd/ward-server &
sleep 1 && curl -s localhost:8080/v1/health && kill %1
```

Expected: `{"status":"ok"}`.

- [ ] **Step 10: Commit**

```bash
git add go.mod .gitignore internal/server cmd/ward-server
git commit -m "feat: ward-server skeleton with health endpoint"
```

---

## Task 2: Postgres, migrations, and the store package

**Files:**
- Create: `docker-compose.yml`, `deploy/seaweedfs-s3.json`, `internal/store/store.go`, `internal/store/migrations/00001_init.sql`, `internal/store/store_test.go`
- Modify: `go.mod` (adds pgx, goose, uuid)

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces:
  - `store.Migrate(ctx context.Context, dsn string) error` — package-level, not a method: it opens and closes its own `*sql.DB` and has nothing to do with the pool
  - `store.Open(ctx context.Context, dsn string) (*Store, error)`
  - `(*Store).Close()` — returns nothing; `pgxpool.Pool.Close` does not fail
  - `(*Store).Pool() *pgxpool.Pool` — used only by tests
  - `store.ErrNotFound` — returned by every lookup that misses

- [ ] **Step 1: Add dependencies**

```bash
go get github.com/jackc/pgx/v5 github.com/pressly/goose/v3 github.com/google/uuid
```

- [ ] **Step 2: Write `docker-compose.yml`**

The object store is included now so Task 6 does not have to revisit this file. `s3-init` is a one-shot that creates the bucket and exits.

```yaml
services:
  postgres:
    image: postgres:18
    environment:
      POSTGRES_USER: ward
      POSTGRES_PASSWORD: ward
      POSTGRES_DB: ward
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ward"]
      interval: 2s
      timeout: 3s
      retries: 15

  seaweedfs:
    # Pinned deliberately. Immutability behavior is version-specific on this
    # backend, and beta's conformance suite pins a version it has verified.
    image: chrislusf/seaweedfs:4.40
    command: server -s3 -s3.config=/etc/seaweedfs/s3.json -dir=/data
    volumes:
      - ./deploy/seaweedfs-s3.json:/etc/seaweedfs/s3.json:ro
    ports:
      - "8333:8333"
      - "9333:9333"
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:9333/cluster/healthz"]
      interval: 2s
      timeout: 3s
      retries: 30

  s3-init:
    image: amazon/aws-cli:latest
    depends_on:
      seaweedfs:
        condition: service_healthy
    environment:
      AWS_ACCESS_KEY_ID: wardlocal
      AWS_SECRET_ACCESS_KEY: wardlocalsecret
      AWS_DEFAULT_REGION: us-east-1
    entrypoint: >
      /bin/sh -c "
      aws --endpoint-url http://seaweedfs:8333 s3 mb s3://ward-snapshots || true
      "
```

Create `deploy/seaweedfs-s3.json`. Anonymous access would make presigned URLs meaningless — the whole point is that the signature is the authorization:

```json
{
  "identities": [
    {
      "name": "ward",
      "credentials": [
        {
          "accessKey": "wardlocal",
          "secretKey": "wardlocalsecret"
        }
      ],
      "actions": ["Admin", "Read", "Write", "List", "Tagging"]
    }
  ]
}
```

- [ ] **Step 3: Write the migration**

Create `internal/store/migrations/00001_init.sql`:

```sql
-- +goose Up
CREATE TABLE accounts (
    id                UUID PRIMARY KEY,
    email             TEXT        NOT NULL,
    plan              TEXT        NOT NULL DEFAULT 'unbilled',
    storage_cap_bytes BIGINT      NOT NULL DEFAULT 1073741824,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE devices (
    id               UUID PRIMARY KEY,
    account_id       UUID        NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    name             TEXT        NOT NULL,
    token_id         TEXT        NOT NULL UNIQUE,
    credential_hash  TEXT        NOT NULL,
    provisioned_via  TEXT        NOT NULL,
    last_seen_at     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- P1 has no targets table; snapshots hang off devices directly.
-- P2 introduces targets and migrates source_path onto them.
CREATE TABLE snapshots (
    id                UUID PRIMARY KEY,
    device_id         UUID        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    source_path       TEXT        NOT NULL,
    object_key        TEXT        NOT NULL,
    -- Captured from the store at finalize. Empty on unversioned buckets.
    -- Object Lock protects a specific object VERSION, and a PUT over a locked
    -- key legitimately creates a new one, so restores resolve by version id
    -- rather than by key. Storing it now keeps P5 a config change instead of
    -- a migration plus a rewrite of the restore path.
    object_version_id TEXT        NOT NULL DEFAULT '',
    size_bytes        BIGINT,
    checksum          TEXT,
    encryption        TEXT        NOT NULL DEFAULT 'sse',
    state             TEXT        NOT NULL DEFAULT 'pending',
    immutable_until   TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX snapshots_device_created_idx ON snapshots (device_id, created_at DESC);

-- +goose Down
DROP TABLE snapshots;
DROP TABLE devices;
DROP TABLE accounts;
```

- [ ] **Step 4: Write the failing test**

Create `internal/store/store_test.go`:

```go
package store

import (
	"context"
	"os"
	"testing"
)

// testStore migrates the test database, opens a pool, and truncates every
// table so each test starts from a known-empty state. It skips when
// WARD_TEST_DATABASE_URL is unset so `go test ./...` works without Docker.
func testStore(t *testing.T) *Store {
	t.Helper()

	dsn := os.Getenv("WARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WARD_TEST_DATABASE_URL not set; run `make up` first")
	}
	ctx := context.Background()

	if err := Migrate(ctx, dsn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(s.Close)

	if _, err := s.Pool().Exec(ctx, `TRUNCATE accounts, devices, snapshots CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return s
}

func TestMigrateCreatesTables(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	for _, table := range []string{"accounts", "devices", "snapshots"} {
		var count int
		if err := s.Pool().QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("query %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s has %d rows, want 0", table, count)
		}
	}
}

// Migrate must be safe to run repeatedly — the server calls it on every boot.
func TestMigrateIsIdempotent(t *testing.T) {
	dsn := os.Getenv("WARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WARD_TEST_DATABASE_URL not set; run `make up` first")
	}

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, dsn); err != nil {
			t.Fatalf("Migrate run %d: %v", i+1, err)
		}
	}
}
```

- [ ] **Step 5: Bring up the stack and confirm the test fails**

```bash
docker compose up -d --wait postgres seaweedfs s3-init
```

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -run TestMigrateCreatesTables -v
```

Expected: FAIL — `undefined: Open`.

- [ ] **Step 6: Write the implementation**

Create `internal/store/store.go`:

```go
// Package store owns all Postgres access for ward-server.
//
// Queries run natively through pgx. The only database/sql in this codebase is
// in Migrate, because goose is deliberately driver-agnostic and takes a
// *sql.DB; there is no pgxpool path into it.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver, for Migrate only
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNotFound is returned by every lookup whose row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is the Postgres-backed persistence layer.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to Postgres and verifies the connection is usable.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping postgres: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the connection pool.
func (s *Store) Close() {
	s.pool.Close()
}

// Pool exposes the underlying pool. Tests use it; handlers must not.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Migrate applies every pending migration and returns.
//
// It opens its own short-lived *sql.DB rather than borrowing the pool: goose
// requires one, and confining it here keeps database/sql out of every other
// file. The session locker takes a Postgres advisory lock for the duration,
// so two server replicas booting at once cannot race each other — migrations
// run on startup, which makes that a real scenario rather than a theoretical
// one.
func Migrate(ctx context.Context, dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("store: open migration connection: %w", err)
	}
	defer func() { _ = db.Close() }()

	// The session locker holds one connection for the whole migration, so the
	// pool needs room for it plus the connection running the migrations.
	db.SetMaxOpenConns(2)

	migrations, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("store: locate migrations: %w", err)
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("store: build migration locker: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations,
		goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("store: build migration provider: %w", err)
	}

	if _, err := provider.UpContext(ctx); err != nil {
		return fmt.Errorf("store: run migrations: %w", err)
	}
	return nil
}
```

Note the `fs.Sub`: the embed rooted the files at `migrations/`, but `NewProvider` expects an FS whose root *is* the migrations directory.

- [ ] **Step 7: Run the test and confirm it passes**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -run TestMigrateCreatesTables -v
```

Expected: PASS.

- [ ] **Step 8: Commit**

```bash
git add docker-compose.yml deploy internal/store go.mod go.sum
git commit -m "feat: postgres store with goose migrations"
```

---

## Task 3: Credential generation and verification

Pure logic, no I/O beyond `crypto/rand`. This is the security core of P1 and gets the most thorough unit tests in the plan.

**Files:**
- Create: `internal/credential/credential.go`, `internal/credential/credential_test.go`
- Modify: `go.mod` (adds `golang.org/x/crypto`)

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `type Credential struct { Raw, TokenID, Hash string }`
  - `credential.Generate() (Credential, error)`
  - `credential.Parse(raw string) (tokenID, secret string, err error)`
  - `credential.Verify(secret, encodedHash string) (bool, error)`

The wire format is `ward_<tokenID>_<secret>`:
- `tokenID` — 16 lowercase hex chars (8 random bytes). Stored in plaintext and uniquely indexed, so auth is a single indexed lookup rather than a scan over every device.
- `secret` — 43 unpadded base64url chars (32 random bytes). Stored only as an argon2id hash.

Because base64url includes `_`, parsing **must** use `strings.SplitN(raw, "_", 3)`. A plain `Split` will break on roughly half of all generated credentials — there is a test for exactly this.

- [ ] **Step 1: Add the dependency**

```bash
go get golang.org/x/crypto/argon2
```

- [ ] **Step 2: Write the failing tests**

Create `internal/credential/credential_test.go`:

```go
package credential

import (
	"strings"
	"testing"
)

func TestGenerateProducesParseableCredential(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if !strings.HasPrefix(c.Raw, "ward_") {
		t.Fatalf("Raw = %q, want a ward_ prefix", c.Raw)
	}
	if len(c.TokenID) != 16 {
		t.Fatalf("TokenID = %q, want 16 hex chars", c.TokenID)
	}

	tokenID, secret, err := Parse(c.Raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if tokenID != c.TokenID {
		t.Fatalf("parsed tokenID = %q, want %q", tokenID, c.TokenID)
	}
	if secret == "" {
		t.Fatal("parsed secret is empty")
	}
}

func TestVerifyAcceptsCorrectSecret(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	_, secret, err := Parse(c.Raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	ok, err := Verify(secret, c.Hash)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatal("Verify rejected the correct secret")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	ok, err := Verify("not-the-secret", c.Hash)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if ok {
		t.Fatal("Verify accepted an incorrect secret")
	}
}

// The secret is base64url, whose alphabet includes '_'. Parsing must not
// assume the credential contains exactly two underscores.
func TestParseHandlesUnderscoresInSecret(t *testing.T) {
	tokenID, secret, err := Parse("ward_0123456789abcdef_aa_bb_cc")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if tokenID != "0123456789abcdef" {
		t.Fatalf("tokenID = %q, want %q", tokenID, "0123456789abcdef")
	}
	if secret != "aa_bb_cc" {
		t.Fatalf("secret = %q, want %q", secret, "aa_bb_cc")
	}
}

func TestGenerateIsUnique(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		c, err := Generate()
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		if seen[c.TokenID] {
			t.Fatalf("duplicate TokenID %q after %d iterations", c.TokenID, i)
		}
		seen[c.TokenID] = true
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, raw := range []string{
		"",
		"ward_",
		"ward_short_secret",
		"nope_0123456789abcdef_secret",
		"0123456789abcdef_secret",
	} {
		if _, _, err := Parse(raw); err == nil {
			t.Fatalf("Parse(%q) returned nil error, want a failure", raw)
		}
	}
}

func TestVerifyRejectsMalformedHash(t *testing.T) {
	for _, hash := range []string{
		"",
		"not-a-hash",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
	} {
		if _, err := Verify("secret", hash); err == nil {
			t.Fatalf("Verify with hash %q returned nil error, want a failure", hash)
		}
	}
}
```

- [ ] **Step 3: Run them and confirm they fail**

```bash
go test ./internal/credential/ -v
```

Expected: FAIL — `undefined: Generate`.

- [ ] **Step 4: Write the implementation**

Create `internal/credential/credential.go`:

```go
// Package credential generates and verifies ward machine credentials.
//
// A credential is formatted as ward_<tokenID>_<secret>, where tokenID is a
// plaintext lookup key and secret is the part that is hashed. Splitting the
// two lets authentication be a single indexed query followed by one hash
// comparison, rather than a hash comparison against every device.
package credential

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters. These are the OWASP low-memory recommendation. The
// secret is 256 bits of entropy rather than a human password, so the work
// factor exists to slow an offline attacker with the database, not to make
// guessing infeasible — guessing already is.
const (
	argonTime    uint32 = 2
	argonMemory  uint32 = 19 * 1024 // KiB
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	saltLen             = 16

	tokenIDBytes = 8
	secretBytes  = 32
	tokenIDLen   = tokenIDBytes * 2 // hex
)

// Credential is a freshly minted machine credential. Raw is shown to the
// caller exactly once and never persisted; only TokenID and Hash are stored.
type Credential struct {
	Raw     string
	TokenID string
	Hash    string
}

// Generate mints a new credential.
func Generate() (Credential, error) {
	idBytes := make([]byte, tokenIDBytes)
	if _, err := rand.Read(idBytes); err != nil {
		return Credential{}, fmt.Errorf("credential: read random token id: %w", err)
	}
	secBytes := make([]byte, secretBytes)
	if _, err := rand.Read(secBytes); err != nil {
		return Credential{}, fmt.Errorf("credential: read random secret: %w", err)
	}

	tokenID := hex.EncodeToString(idBytes)
	secret := base64.RawURLEncoding.EncodeToString(secBytes)

	hash, err := hashSecret(secret)
	if err != nil {
		return Credential{}, err
	}

	return Credential{
		Raw:     "ward_" + tokenID + "_" + secret,
		TokenID: tokenID,
		Hash:    hash,
	}, nil
}

// Parse splits a raw credential into its lookup key and its secret.
func Parse(raw string) (tokenID, secret string, err error) {
	parts := strings.SplitN(raw, "_", 3)
	if len(parts) != 3 {
		return "", "", errors.New("credential: malformed token")
	}
	if parts[0] != "ward" || len(parts[1]) != tokenIDLen || parts[2] == "" {
		return "", "", errors.New("credential: malformed token")
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return "", "", errors.New("credential: malformed token id")
	}
	return parts[1], parts[2], nil
}

// Verify reports whether secret matches encoded, an argon2id hash string.
func Verify(secret, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	// A well-formed encoding splits into: "", "argon2id", "v=19",
	// "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("credential: malformed hash")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("credential: unsupported argon2 version")
	}

	var memory, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false, errors.New("credential: malformed hash parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errors.New("credential: malformed salt")
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, errors.New("credential: malformed hash digest")
	}

	got := argon2.IDKey([]byte(secret), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

func hashSecret(secret string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("credential: read random salt: %w", err)
	}
	key := argon2.IDKey([]byte(secret), salt, argonTime, argonMemory, argonThreads, argonKeyLen)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}
```

- [ ] **Step 5: Run the tests and confirm they pass**

```bash
go test ./internal/credential/ -v
```

Expected: PASS, 7 tests.

- [ ] **Step 6: Commit**

```bash
git add internal/credential go.mod go.sum
git commit -m "feat: machine credential generation and argon2id verification"
```

---

## Task 4: Signup endpoint

**Files:**
- Create: `internal/store/query.go`, `internal/store/accounts.go`, `internal/store/accounts_test.go`, `internal/store/queries/insert_account.sql`, `internal/store/queries/insert_device.sql`, `internal/store/queries/select_account_by_id.sql`, `internal/server/signup.go`, `internal/server/signup_test.go`
- Modify: `internal/server/server.go` (New takes a store; route added), `cmd/ward-server/main.go` (wires the store)

**Interfaces:**
- Consumes: `store.Open`, `store.ErrNotFound`, `credential.Generate`.
- Produces:
  - `store.queryOne[T](ctx, q querier, sql string, args pgx.NamedArgs) (T, error)` and `store.queryAll[T](...) ([]T, error)` — unexported, used by Task 7 as well
  - `type store.Account struct { ID, Email, Plan string; StorageCapBytes int64; CreatedAt time.Time }` — every field carrying a `db` tag
  - `type store.Device struct { ID, AccountID, Name, TokenID, CredentialHash, ProvisionedVia string; CreatedAt time.Time }` — likewise
  - `(*store.Store).CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (Account, Device, error)`
  - `(*store.Store).AccountByID(ctx context.Context, id string) (Account, error)`
  - `server.New(st *store.Store) *Server`
  - `POST /v1/signup` → `201` `{"account_id","device_id","email","credential"}`

- [ ] **Step 1: Write the failing store test**

Create `internal/store/accounts_test.go`:

```go
package store

import (
	"context"
	"errors"
	"testing"
)

func TestCreateAccountWithDevice(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	acct, dev, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "0123456789abcdef", "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("CreateAccountWithDevice: %v", err)
	}

	if acct.ID == "" || dev.ID == "" {
		t.Fatalf("empty ids: account=%q device=%q", acct.ID, dev.ID)
	}
	if acct.Email != "a@example.com" {
		t.Fatalf("Email = %q, want %q", acct.Email, "a@example.com")
	}
	if acct.Plan != "unbilled" {
		t.Fatalf("Plan = %q, want %q", acct.Plan, "unbilled")
	}
	if dev.AccountID != acct.ID {
		t.Fatalf("device.AccountID = %q, want %q", dev.AccountID, acct.ID)
	}

	got, err := s.AccountByID(ctx, acct.ID)
	if err != nil {
		t.Fatalf("AccountByID: %v", err)
	}
	if got.ID != acct.ID {
		t.Fatalf("round-tripped id = %q, want %q", got.ID, acct.ID)
	}
}

func TestAccountByIDMissingReturnsErrNotFound(t *testing.T) {
	s := testStore(t)

	_, err := s.AccountByID(context.Background(), "00000000-0000-0000-0000-000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCreateAccountWithDeviceRejectsDuplicateTokenID(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	if _, _, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "dupe", "$h", "signup"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if _, _, err := s.CreateAccountWithDevice(ctx, "b@example.com", "server", "dupe", "$h", "signup"); err == nil {
		t.Fatal("second insert with a duplicate token_id succeeded, want an error")
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -run TestCreateAccountWithDevice -v
```

Expected: FAIL — `s.CreateAccountWithDevice undefined`.

- [ ] **Step 3: Write the query helpers**

Create `internal/store/query.go`:

```go
package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// querier is satisfied by both *pgxpool.Pool and pgx.Tx, so every query
// helper works identically inside and outside a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// queryOne runs sql and scans exactly one row into T by column name.
// It returns pgx.ErrNoRows when nothing matched; callers translate that into
// store.ErrNotFound where a miss is expected.
func queryOne[T any](ctx context.Context, q querier, sql string, args pgx.NamedArgs) (T, error) {
	var zero T
	rows, err := q.Query(ctx, sql, args)
	if err != nil {
		return zero, err
	}
	return pgx.CollectOneRow(rows, pgx.RowToStructByName[T])
}

// queryAll runs sql and scans every row into a []T by column name.
func queryAll[T any](ctx context.Context, q querier, sql string, args pgx.NamedArgs) ([]T, error) {
	rows, err := q.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}
```

- [ ] **Step 4: Write the SQL files**

Create `internal/store/queries/insert_account.sql`:

```sql
INSERT INTO accounts (id, email)
VALUES (@id, @email)
RETURNING id, email, plan, storage_cap_bytes, created_at;
```

Create `internal/store/queries/insert_device.sql`:

```sql
INSERT INTO devices (id, account_id, name, token_id, credential_hash, provisioned_via)
VALUES (@id, @account_id, @name, @token_id, @credential_hash, @provisioned_via)
RETURNING id, account_id, name, token_id, credential_hash, provisioned_via, created_at;
```

Create `internal/store/queries/select_account_by_id.sql`:

```sql
SELECT id, email, plan, storage_cap_bytes, created_at
FROM accounts
WHERE id = @id;
```

- [ ] **Step 5: Write the store implementation**

Create `internal/store/accounts.go`:

```go
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/insert_account.sql
var insertAccountSQL string

//go:embed queries/insert_device.sql
var insertDeviceSQL string

//go:embed queries/select_account_by_id.sql
var selectAccountByIDSQL string

// Account is a ward billing and ownership boundary.
type Account struct {
	ID              string    `db:"id"`
	Email           string    `db:"email"`
	Plan            string    `db:"plan"`
	StorageCapBytes int64     `db:"storage_cap_bytes"`
	CreatedAt       time.Time `db:"created_at"`
}

// Device is one machine authorized against an account. Devices own snapshots.
type Device struct {
	ID             string    `db:"id"`
	AccountID      string    `db:"account_id"`
	Name           string    `db:"name"`
	TokenID        string    `db:"token_id"`
	CredentialHash string    `db:"credential_hash"`
	ProvisionedVia string    `db:"provisioned_via"`
	CreatedAt      time.Time `db:"created_at"`
}

// CreateAccountWithDevice atomically creates an account and its first device.
// Either both rows land or neither does — a signup that produced an account
// with no credential would leave the caller unable to do anything at all.
func (s *Store) CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (Account, Device, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	acct, err := queryOne[Account](ctx, tx, insertAccountSQL, pgx.NamedArgs{
		"id":    uuid.NewString(),
		"email": email,
	})
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: insert account: %w", err)
	}

	dev, err := queryOne[Device](ctx, tx, insertDeviceSQL, pgx.NamedArgs{
		"id":              uuid.NewString(),
		"account_id":      acct.ID,
		"name":            deviceName,
		"token_id":        tokenID,
		"credential_hash": credentialHash,
		"provisioned_via": provisionedVia,
	})
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: insert device: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Account{}, Device{}, fmt.Errorf("store: commit signup: %w", err)
	}
	return acct, dev, nil
}

// AccountByID looks up a single account.
func (s *Store) AccountByID(ctx context.Context, id string) (Account, error) {
	acct, err := queryOne[Account](ctx, s.pool, selectAccountByIDSQL, pgx.NamedArgs{"id": id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("store: select account: %w", err)
	}
	return acct, nil
}
```

- [ ] **Step 6: Run the store tests and confirm they pass**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -v
```

Expected: PASS.

Note: `AccountByID` with a non-UUID string returns a driver error rather than `ErrNotFound`. That is acceptable — ids come from the database, never from user input, in P1.

- [ ] **Step 7: Write the failing handler test**

Create `internal/server/signup_test.go`:

```go
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSignupRejectsMissingEmail(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/signup", strings.NewReader(`{}`))

	New(nil).Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "INVALID_EMAIL" {
		t.Fatalf("error code = %q, want %q", body.Error.Code, "INVALID_EMAIL")
	}
}

func TestSignupRejectsMalformedJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/signup", strings.NewReader(`{`))

	New(nil).Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
```

Validation runs before the store is touched, so these two cases pass a `nil` store deliberately. The success path is covered end to end in Task 13.

- [ ] **Step 8: Run it and confirm it fails**

```bash
go test ./internal/server/ -run TestSignup -v
```

Expected: FAIL — `too many arguments in call to New`.

- [ ] **Step 9: Update `server.go` to take a store and register the route**

Replace the `Server`, `New`, and `Routes` definitions in `internal/server/server.go` with:

```go
// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store *store.Store
}

// New builds a Server over the given store.
func New(st *store.Store) *Server {
	return &Server{store: st}
}

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/signup", s.handleSignup)
	return mux
}
```

Add `"github.com/pem-sh/ward/internal/store"` to the import block. Update the existing `TestHealthReturnsOK` to call `New(nil)`.

- [ ] **Step 10: Write the signup handler**

Create `internal/server/signup.go`:

```go
package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/pem-sh/ward/internal/credential"
)

type signupRequest struct {
	Email      string `json:"email"`
	DeviceName string `json:"device_name"`
}

type signupResponse struct {
	AccountID  string `json:"account_id"`
	DeviceID   string `json:"device_id"`
	Email      string `json:"email"`
	Credential string `json:"credential"`
}

func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	var req signupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}

	email := strings.TrimSpace(req.Email)
	if !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "INVALID_EMAIL", "a valid email address is required")
		return
	}

	deviceName := strings.TrimSpace(req.DeviceName)
	if deviceName == "" {
		deviceName = "unnamed-device"
	}

	cred, err := credential.Generate()
	if err != nil {
		slog.Error("generate credential", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not issue a credential")
		return
	}

	acct, dev, err := s.store.CreateAccountWithDevice(r.Context(), email, deviceName, cred.TokenID, cred.Hash, "signup")
	if err != nil {
		slog.Error("create account", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not create the account")
		return
	}

	// cred.Raw is returned here and never again — it is not stored.
	writeJSON(w, http.StatusCreated, signupResponse{
		AccountID:  acct.ID,
		DeviceID:   dev.ID,
		Email:      acct.Email,
		Credential: cred.Raw,
	})
}
```

- [ ] **Step 11: Run the server tests and confirm they pass**

```bash
go test ./internal/server/ -v
```

Expected: PASS.

- [ ] **Step 12: Wire the store into the entrypoint**

Replace the body of `main` in `cmd/ward-server/main.go`:

```go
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

	slog.Info("ward-server listening", "addr", addr)
	if err := http.ListenAndServe(addr, server.New(st).Routes()); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
```

Add `"context"` and `"github.com/pem-sh/ward/internal/store"` to the imports.

- [ ] **Step 13: Verify signup works against a live server**

```bash
WARD_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go run ./cmd/ward-server &
sleep 2 && curl -s -X POST localhost:8080/v1/signup -d '{"email":"a@example.com"}' && kill %1
```

Expected: a JSON object whose `credential` starts with `ward_`.

- [ ] **Step 14: Commit**

```bash
git add internal/store internal/server cmd/ward-server
git commit -m "feat: headless signup issuing a machine credential"
```

---

## Task 5: Bearer authentication

**Files:**
- Create: `internal/server/auth.go`, `internal/server/auth_test.go`, `internal/server/account.go`, `internal/store/queries/select_device_by_token_id.sql`, `internal/store/queries/touch_device.sql`
- Modify: `internal/store/accounts.go` (adds `DeviceByTokenID`, `TouchDevice`), `internal/store/accounts_test.go`, `internal/server/server.go` (wraps protected routes)

**Interfaces:**
- Consumes: `credential.Parse`, `credential.Verify`, `store.ErrNotFound`.
- Produces:
  - `(*store.Store).DeviceByTokenID(ctx context.Context, tokenID string) (Device, error)`
  - `(*store.Store).TouchDevice(ctx context.Context, deviceID string) error`
  - `(*Server).requireAuth(next http.HandlerFunc) http.HandlerFunc`
  - `deviceFromContext(ctx context.Context) store.Device` — every protected handler reads its caller from here
  - `GET /v1/account` → `200` `{"account_id","email","plan","storage_cap_bytes"}`

- [ ] **Step 1: Write the failing store test**

Append to `internal/store/accounts_test.go`:

```go
func TestDeviceByTokenID(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	_, dev, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "0123456789abcdef", "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("CreateAccountWithDevice: %v", err)
	}

	got, err := s.DeviceByTokenID(ctx, "0123456789abcdef")
	if err != nil {
		t.Fatalf("DeviceByTokenID: %v", err)
	}
	if got.ID != dev.ID {
		t.Fatalf("id = %q, want %q", got.ID, dev.ID)
	}
	if got.CredentialHash != "$argon2id$fake" {
		t.Fatalf("CredentialHash = %q, want %q", got.CredentialHash, "$argon2id$fake")
	}
}

func TestDeviceByTokenIDMissingReturnsErrNotFound(t *testing.T) {
	s := testStore(t)

	_, err := s.DeviceByTokenID(context.Background(), "nosuchtoken")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -run TestDeviceByTokenID -v
```

Expected: FAIL — `s.DeviceByTokenID undefined`.

- [ ] **Step 3: Add the SQL files**

Create `internal/store/queries/select_device_by_token_id.sql`:

```sql
SELECT id, account_id, name, token_id, credential_hash, provisioned_via, created_at
FROM devices
WHERE token_id = @token_id;
```

Create `internal/store/queries/touch_device.sql`:

```sql
UPDATE devices
SET last_seen_at = now()
WHERE id = @id;
```

- [ ] **Step 4: Add the store methods**

Append to `internal/store/accounts.go`, and add the two embeds beside the existing ones:

```go
//go:embed queries/select_device_by_token_id.sql
var selectDeviceByTokenIDSQL string

//go:embed queries/touch_device.sql
var touchDeviceSQL string

// DeviceByTokenID resolves the plaintext lookup half of a credential.
func (s *Store) DeviceByTokenID(ctx context.Context, tokenID string) (Device, error) {
	dev, err := queryOne[Device](ctx, s.pool, selectDeviceByTokenIDSQL, pgx.NamedArgs{"token_id": tokenID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, fmt.Errorf("store: select device: %w", err)
	}
	return dev, nil
}

// TouchDevice records that a device just authenticated.
func (s *Store) TouchDevice(ctx context.Context, deviceID string) error {
	if _, err := s.pool.Exec(ctx, touchDeviceSQL, pgx.NamedArgs{"id": deviceID}); err != nil {
		return fmt.Errorf("store: touch device: %w", err)
	}
	return nil
}
```

- [ ] **Step 5: Run the store tests and confirm they pass**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -v
```

Expected: PASS.

- [ ] **Step 6: Write the failing middleware test**

Create `internal/server/auth_test.go`:

```go
package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// These cases are all rejected before the store is consulted, so a nil
// store is safe. Accepting a valid credential is proven end to end in Task 13.
func TestRequireAuthRejectsBadCredentials(t *testing.T) {
	tests := []struct {
		name   string
		header string
	}{
		{"missing header", ""},
		{"wrong scheme", "Basic abc"},
		{"empty bearer", "Bearer "},
		{"malformed token", "Bearer not-a-ward-token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			h := New(nil).requireAuth(func(http.ResponseWriter, *http.Request) { called = true })

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			h(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if called {
				t.Fatal("the protected handler ran despite a rejected credential")
			}
		})
	}
}
```

- [ ] **Step 7: Run it and confirm it fails**

```bash
go test ./internal/server/ -run TestRequireAuth -v
```

Expected: FAIL — `s.requireAuth undefined`.

- [ ] **Step 8: Write the middleware**

Create `internal/server/auth.go`:

```go
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/pem-sh/ward/internal/credential"
	"github.com/pem-sh/ward/internal/store"
)

type contextKey string

const deviceContextKey contextKey = "ward.device"

// requireAuth authenticates a bearer machine credential and puts the calling
// device into the request context. Every failure mode returns an identical
// 401 so the endpoint does not reveal whether a token id exists.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r)
		if !ok {
			unauthorized(w)
			return
		}

		tokenID, secret, err := credential.Parse(raw)
		if err != nil {
			unauthorized(w)
			return
		}

		dev, err := s.store.DeviceByTokenID(r.Context(), tokenID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				slog.Error("lookup device", "error", err)
			}
			unauthorized(w)
			return
		}

		valid, err := credential.Verify(secret, dev.CredentialHash)
		if err != nil {
			slog.Error("verify credential", "error", err, "device_id", dev.ID)
			unauthorized(w)
			return
		}
		if !valid {
			unauthorized(w)
			return
		}

		if err := s.store.TouchDevice(r.Context(), dev.ID); err != nil {
			// Not fatal: last_seen_at is a convenience, not a control.
			slog.Warn("touch device", "error", err, "device_id", dev.ID)
		}

		next(w, r.WithContext(context.WithValue(r.Context(), deviceContextKey, dev)))
	}
}

// deviceFromContext returns the authenticated device. It is only valid inside
// a handler wrapped by requireAuth, and panics otherwise — a handler that
// reads a device without requiring one is a wiring bug, not a runtime error.
func deviceFromContext(ctx context.Context) store.Device {
	dev, ok := ctx.Value(deviceContextKey).(store.Device)
	if !ok {
		panic("server: deviceFromContext called outside requireAuth")
	}
	return dev
}

func bearerToken(r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	return token, token != ""
}

func unauthorized(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "a valid machine credential is required")
}
```

- [ ] **Step 9: Write the account handler**

Create `internal/server/account.go`:

```go
package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/pem-sh/ward/internal/store"
)

type accountResponse struct {
	AccountID       string `json:"account_id"`
	Email           string `json:"email"`
	Plan            string `json:"plan"`
	StorageCapBytes int64  `json:"storage_cap_bytes"`
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	acct, err := s.store.AccountByID(r.Context(), dev.AccountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "account not found")
			return
		}
		slog.Error("load account", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not load the account")
		return
	}

	writeJSON(w, http.StatusOK, accountResponse{
		AccountID:       acct.ID,
		Email:           acct.Email,
		Plan:            acct.Plan,
		StorageCapBytes: acct.StorageCapBytes,
	})
}
```

- [ ] **Step 10: Register the protected route**

In `internal/server/server.go`, add to `Routes` after the signup line:

```go
	mux.HandleFunc("GET /v1/account", s.requireAuth(s.handleGetAccount))
```

- [ ] **Step 11: Run the tests and confirm they pass**

```bash
go test ./internal/server/ -v
```

Expected: PASS.

- [ ] **Step 12: Verify auth end to end by hand**

```bash
WARD_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go run ./cmd/ward-server &
sleep 2
CRED=$(curl -s -X POST localhost:8080/v1/signup -d '{"email":"a@example.com"}' | sed -n 's/.*"credential":"\([^"]*\)".*/\1/p')
curl -s -H "Authorization: Bearer $CRED" localhost:8080/v1/account
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer ward_0123456789abcdef_wrong" localhost:8080/v1/account
kill %1
```

Expected: the account JSON, then `401`.

- [ ] **Step 13: Commit**

```bash
git add internal/store internal/server
git commit -m "feat: bearer credential authentication and account endpoint"
```

---

## Task 6: Object storage

**Files:**
- Create: `internal/blob/blob.go`, `internal/blob/blob_test.go`
- Modify: `go.mod` (adds aws-sdk-go-v2)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces:
  - `type blob.Config struct { Endpoint, PresignEndpoint, Region, Bucket, AccessKeyID, SecretAccessKey, Checksums string }`
  - `blob.ChecksumsWhenRequired` / `blob.ChecksumsWhenSupported`
  - `blob.New(ctx context.Context, cfg Config) (*Store, error)`
  - `(*blob.Store).PresignPut(ctx context.Context, key string, ttl time.Duration) (url string, expiresAt time.Time, err error)`
  - `(*blob.Store).PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (url string, expiresAt time.Time, err error)` — empty `versionID` resolves by key
  - `(*blob.Store).Verify(ctx context.Context, key string) (size int64, sha256hex, versionID string, err error)`

**Why there are two endpoints.** Inside Docker the server reaches the object store at `http://seaweedfs:8333`, but a presigned URL is signed over its own host, so a URL signed for `seaweedfs:8333` is unusable from the host machine where `ward` runs — and rewriting the host afterward invalidates the signature. So `blob` builds two S3 clients over one credential set: `Endpoint` for the server's own reads, `PresignEndpoint` for URLs handed to clients. `PresignEndpoint` defaults to `Endpoint` when unset, which is the correct behavior in production where both are the same public host.

- [ ] **Step 1: Add dependencies**

```bash
go get github.com/aws/aws-sdk-go-v2/config github.com/aws/aws-sdk-go-v2/credentials github.com/aws/aws-sdk-go-v2/service/s3
```

- [ ] **Step 2: Write the failing test**

Create `internal/blob/blob_test.go`:

```go
package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func testBlobStore(t *testing.T) *Store {
	t.Helper()

	endpoint := os.Getenv("WARD_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("WARD_TEST_S3_ENDPOINT not set; run `make up` first")
	}

	s, err := New(context.Background(), Config{
		Endpoint:        endpoint,
		Region:          "us-east-1",
		Bucket:          "ward-snapshots",
		AccessKeyID:     "wardlocal",
		SecretAccessKey: "wardlocalsecret",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func TestPresignRoundTrip(t *testing.T) {
	s := testBlobStore(t)
	ctx := context.Background()

	key := "test/" + t.Name() + ".bin"
	payload := []byte("ward round trip payload")
	want := sha256.Sum256(payload)

	putURL, expiresAt, err := s.PresignPut(ctx, key, 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if !expiresAt.After(time.Now()) {
		t.Fatalf("expiresAt = %v, want a future time", expiresAt)
	}

	putReq, err := http.NewRequest(http.MethodPut, putURL, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("build PUT: %v", err)
	}
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer func() { _ = putResp.Body.Close() }()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200", putResp.StatusCode)
	}

	size, sum, _, err := s.Verify(ctx, key)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	if sum != hex.EncodeToString(want[:]) {
		t.Fatalf("checksum = %q, want %q", sum, hex.EncodeToString(want[:]))
	}

	getURL, _, err := s.PresignGet(ctx, key, "", 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	getResp, err := http.Get(getURL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = getResp.Body.Close() }()
	got, err := io.ReadAll(getResp.Body)
	if err != nil {
		t.Fatalf("read GET body: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded %q, want %q", got, payload)
	}
}

func TestVerifyMissingObjectFails(t *testing.T) {
	s := testBlobStore(t)

	if _, _, _, err := s.Verify(context.Background(), "test/definitely-not-here.bin"); err == nil {
		t.Fatal("Verify on a missing key returned nil error, want a failure")
	}
}

// These three are pure and need no object store. The default matters: the SDK's
// own default breaks several S3-compatible stores, so a regression here would
// silently narrow which backends ward works against.
func TestResolveChecksumsDefaultsToWhenRequired(t *testing.T) {
	req, resp, err := resolveChecksums("")
	if err != nil {
		t.Fatalf("resolveChecksums: %v", err)
	}
	if req != aws.RequestChecksumCalculationWhenRequired {
		t.Fatalf("request calculation = %v, want when-required", req)
	}
	if resp != aws.ResponseChecksumValidationWhenRequired {
		t.Fatalf("response validation = %v, want when-required", resp)
	}
}

func TestResolveChecksumsWhenSupported(t *testing.T) {
	req, resp, err := resolveChecksums(ChecksumsWhenSupported)
	if err != nil {
		t.Fatalf("resolveChecksums: %v", err)
	}
	if req != aws.RequestChecksumCalculationWhenSupported {
		t.Fatalf("request calculation = %v, want when-supported", req)
	}
	if resp != aws.ResponseChecksumValidationWhenSupported {
		t.Fatalf("response validation = %v, want when-supported", resp)
	}
}

func TestResolveChecksumsRejectsUnknownMode(t *testing.T) {
	if _, _, err := resolveChecksums("sometimes"); err == nil {
		t.Fatal("resolveChecksums accepted an unknown mode")
	}
}
```

Add `"github.com/aws/aws-sdk-go-v2/aws"` to the test file's imports.

- [ ] **Step 3: Run it and confirm it fails**

```bash
WARD_TEST_S3_ENDPOINT=http://localhost:8333 go test ./internal/blob/ -v
```

Expected: FAIL — `undefined: New`.

- [ ] **Step 4: Write the implementation**

Create `internal/blob/blob.go`:

```go
// Package blob wraps the S3-compatible object store that holds snapshots.
package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Checksum modes for Config.Checksums.
const (
	// ChecksumsWhenRequired sends and validates integrity checksums only
	// when explicitly asked. This is ward's default — see New.
	ChecksumsWhenRequired = "when_required"
	// ChecksumsWhenSupported is the AWS SDK default: a CRC32 on every
	// upload, validated on every download.
	ChecksumsWhenSupported = "when_supported"
)

// Config describes how to reach the object store.
type Config struct {
	// Endpoint is what ward-server itself connects to.
	Endpoint string
	// PresignEndpoint is the host baked into presigned URLs handed to
	// clients. Defaults to Endpoint; they differ only in local Docker,
	// where the server says "seaweedfs:8333" and the CLI says "localhost:8333".
	PresignEndpoint string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	// Checksums selects the SDK's integrity-checksum behavior. Empty means
	// ChecksumsWhenRequired.
	Checksums string
}

// resolveChecksums maps a Config.Checksums value onto the SDK's two settings.
func resolveChecksums(mode string) (aws.RequestChecksumCalculation, aws.ResponseChecksumValidation, error) {
	switch mode {
	case "", ChecksumsWhenRequired:
		return aws.RequestChecksumCalculationWhenRequired,
			aws.ResponseChecksumValidationWhenRequired, nil
	case ChecksumsWhenSupported:
		return aws.RequestChecksumCalculationWhenSupported,
			aws.ResponseChecksumValidationWhenSupported, nil
	default:
		return 0, 0, fmt.Errorf("blob: unknown checksum mode %q (want %q or %q)",
			mode, ChecksumsWhenRequired, ChecksumsWhenSupported)
	}
}

// Store issues presigned URLs and verifies stored objects.
type Store struct {
	ops     *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// New builds a Store from cfg.
//
// Checksums default to "when required" rather than the SDK's own default.
// Since v1.74.1 the S3 module attaches a CRC32 to every upload and validates
// one on every download, which several S3-compatible stores reject or mishandle.
// ward's whole premise is "any S3-compatible store", including whatever a
// self-hoster points it at, so the compatible setting is the default and the
// stricter one is opt-in. This costs nothing in integrity terms: ward verifies
// every object with its own SHA-256 at finalize and again at restore.
func New(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("blob: bucket is required")
	}
	if cfg.PresignEndpoint == "" {
		cfg.PresignEndpoint = cfg.Endpoint
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}

	requestChecksums, responseChecksums, err := resolveChecksums(cfg.Checksums)
	if err != nil {
		return nil, err
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("blob: load aws config: %w", err)
	}

	client := func(endpoint string) *s3.Client {
		return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
			if endpoint != "" {
				o.BaseEndpoint = aws.String(endpoint)
			}
			// Most S3-compatible stores serve path-style addressing;
			// virtual-host style needs wildcard DNS per bucket name.
			o.UsePathStyle = true
			o.RequestChecksumCalculation = requestChecksums
			o.ResponseChecksumValidation = responseChecksums
		})
	}

	return &Store{
		ops:     client(cfg.Endpoint),
		presign: s3.NewPresignClient(client(cfg.PresignEndpoint)),
		bucket:  cfg.Bucket,
	}, nil
}

// PresignPut returns a URL the client can PUT an object to directly.
func (s *Store) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("blob: presign put %s: %w", key, err)
	}
	return req.URL, time.Now().Add(ttl), nil
}

// PresignGet returns a URL the client can GET an object from directly.
// An empty versionID resolves by key (unversioned bucket).
func (s *Store) PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error) {
	in := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}
	// An empty version id means the bucket is unversioned; asking for a
	// version there is an error, so only bind it when we actually have one.
	if versionID != "" {
		in.VersionId = aws.String(versionID)
	}
	req, err := s.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("blob: presign get %s: %w", key, err)
	}
	return req.URL, time.Now().Add(ttl), nil
}

// Verify re-reads a stored object and reports its true size, SHA-256, and
// version id.
//
// The upload bypassed ward-server entirely, so this is the only moment at
// which the server observes the bytes it is about to take responsibility for.
// It streams the whole object, which is acceptable while P1 targets are small
// single files; P7 replaces it with S3 native checksums so the bytes never
// transit the server at all.
func (s *Store) Verify(ctx context.Context, key string) (int64, string, string, error) {
	out, err := s.ops.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return 0, "", "", fmt.Errorf("blob: get %s: %w", key, err)
	}
	defer func() { _ = out.Body.Close() }()

	hasher := sha256.New()
	size, err := io.Copy(hasher, out.Body)
	if err != nil {
		return 0, "", "", fmt.Errorf("blob: read %s: %w", key, err)
	}

	// Empty on an unversioned bucket, which is the P1 case. Recorded anyway:
	// P5 turns versioning and Object Lock on, and restores must already be
	// resolving by version id when that happens.
	var versionID string
	if out.VersionId != nil {
		versionID = *out.VersionId
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), versionID, nil
}
```

- [ ] **Step 5: Run the tests and confirm they pass**

```bash
WARD_TEST_S3_ENDPOINT=http://localhost:8333 go test ./internal/blob/ -v
```

Expected: PASS, 5 tests. The three `resolveChecksums` cases also pass with `WARD_TEST_S3_ENDPOINT` unset — only the two round-trip tests skip.

- [ ] **Step 6: Commit**

```bash
git add internal/blob go.mod go.sum
git commit -m "feat: s3 presigning and server-side object verification"
```

---

## Task 7: Snapshot lifecycle endpoints

**Files:**
- Create: `internal/store/snapshots.go`, `internal/store/snapshots_test.go`, `internal/server/snapshots.go`, and five files under `internal/store/queries/`: `insert_snapshot.sql`, `set_snapshot_object_key.sql`, `commit_snapshot.sql`, `select_snapshot_by_id.sql`, `list_snapshots.sql`
- Modify: `internal/server/server.go` (New takes a blob store; four routes), `cmd/ward-server/main.go` (wires blob config)

**Interfaces:**
- Consumes: `blob.Store`, `store.Device`, `deviceFromContext`, `store.queryOne` / `store.queryAll` from Task 4.
- Produces:
  - `type store.Snapshot struct { ID, DeviceID, SourcePath, ObjectKey, ObjectVersionID, Checksum, Encryption, State string; SizeBytes int64; ImmutableUntil *time.Time; CreatedAt time.Time }` — every field carrying a `db` tag
  - `(*store.Store).CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (Snapshot, error)`
  - `(*store.Store).SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (Snapshot, error)`
  - `(*store.Store).CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (Snapshot, error)`
  - `(*store.Store).SnapshotByID(ctx context.Context, id, deviceID string) (Snapshot, error)`
  - `(*store.Store).ListSnapshots(ctx context.Context, deviceID string) ([]Snapshot, error)`
  - `server.New(st *store.Store, blobs *blob.Store) *Server`

Every snapshot query takes a `deviceID` and filters on it. That filter **is** the authorization check — there is no separate ownership test to forget, because a query scoped to the wrong device simply returns no rows.

- [ ] **Step 1: Write the failing store test**

Create `internal/store/snapshots_test.go`:

```go
package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedDevice(t *testing.T, s *Store, tokenID string) Device {
	t.Helper()
	_, dev, err := s.CreateAccountWithDevice(context.Background(), tokenID+"@example.com", "laptop", tokenID, "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("seed device: %v", err)
	}
	return dev
}

func TestCreateAndCommitSnapshot(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	dev := seedDevice(t, s, "aaaaaaaaaaaaaaaa")

	snap, err := s.CreateSnapshot(ctx, dev.ID, "/tmp/foo.txt", "key/foo.tar.zst")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if snap.State != "pending" {
		t.Fatalf("State = %q, want %q", snap.State, "pending")
	}

	until := time.Now().Add(7 * 24 * time.Hour)
	committed, err := s.CommitSnapshot(ctx, snap.ID, dev.ID, 1234, "abc123", "v1", until)
	if err != nil {
		t.Fatalf("CommitSnapshot: %v", err)
	}
	if committed.State != "committed" {
		t.Fatalf("State = %q, want %q", committed.State, "committed")
	}
	if committed.SizeBytes != 1234 {
		t.Fatalf("SizeBytes = %d, want 1234", committed.SizeBytes)
	}
	// Restores resolve by version id, so it has to survive the round trip.
	if committed.ObjectVersionID != "v1" {
		t.Fatalf("ObjectVersionID = %q, want %q", committed.ObjectVersionID, "v1")
	}
	if committed.ImmutableUntil == nil {
		t.Fatal("ImmutableUntil is nil, want a timestamp")
	}
}

// A device must not be able to finalize or read another device's snapshot.
func TestSnapshotQueriesAreScopedToDevice(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	mine := seedDevice(t, s, "bbbbbbbbbbbbbbbb")
	theirs := seedDevice(t, s, "cccccccccccccccc")

	snap, err := s.CreateSnapshot(ctx, mine.ID, "/tmp/foo.txt", "key/foo.tar.zst")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	if _, err := s.SnapshotByID(ctx, snap.ID, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SnapshotByID across devices err = %v, want ErrNotFound", err)
	}
	if _, err := s.CommitSnapshot(ctx, snap.ID, theirs.ID, 1, "x", "v1", time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CommitSnapshot across devices err = %v, want ErrNotFound", err)
	}
}

// ListSnapshots is newest-first and hides snapshots that never finalized.
func TestListSnapshotsOrdersNewestFirstAndHidesPending(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	dev := seedDevice(t, s, "dddddddddddddddd")
	until := time.Now().Add(7 * 24 * time.Hour)

	for _, path := range []string{"/tmp/first.txt", "/tmp/second.txt"} {
		snap, err := s.CreateSnapshot(ctx, dev.ID, path, "key/"+path)
		if err != nil {
			t.Fatalf("CreateSnapshot %s: %v", path, err)
		}
		if _, err := s.CommitSnapshot(ctx, snap.ID, dev.ID, 10, "sum", "v1", until); err != nil {
			t.Fatalf("CommitSnapshot %s: %v", path, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := s.CreateSnapshot(ctx, dev.ID, "/tmp/never.txt", "key/never"); err != nil {
		t.Fatalf("CreateSnapshot pending: %v", err)
	}

	list, err := s.ListSnapshots(ctx, dev.ID)
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d snapshots, want 2 (pending must be hidden)", len(list))
	}
	if list[0].SourcePath != "/tmp/second.txt" {
		t.Fatalf("first result = %q, want the newest (%q)", list[0].SourcePath, "/tmp/second.txt")
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -run Snapshot -v
```

Expected: FAIL — `s.CreateSnapshot undefined`.

- [ ] **Step 3: Write the SQL files**

All five return the same column list. `size_bytes` and `checksum` are nullable until finalize, so they are coalesced — and the `AS` aliases are required, because without them `RowToStructByName` sees a column named `coalesce` and fails to match anything.

Create `internal/store/queries/insert_snapshot.sql`:

```sql
INSERT INTO snapshots (id, device_id, source_path, object_key)
VALUES (@id, @device_id, @source_path, @object_key)
RETURNING
    id,
    device_id,
    source_path,
    object_key,
    object_version_id,
    coalesce(size_bytes, 0) AS size_bytes,
    coalesce(checksum, '')  AS checksum,
    encryption,
    state,
    immutable_until,
    created_at;
```

Create `internal/store/queries/set_snapshot_object_key.sql`:

```sql
UPDATE snapshots
SET object_key = @object_key
WHERE id = @id
  AND device_id = @device_id
RETURNING
    id,
    device_id,
    source_path,
    object_key,
    object_version_id,
    coalesce(size_bytes, 0) AS size_bytes,
    coalesce(checksum, '')  AS checksum,
    encryption,
    state,
    immutable_until,
    created_at;
```

Create `internal/store/queries/commit_snapshot.sql`. The `state = 'pending'` guard is what makes a repeat finalize fail loudly instead of silently rewriting a committed snapshot's checksum:

```sql
UPDATE snapshots
SET size_bytes        = @size_bytes,
    checksum          = @checksum,
    object_version_id = @object_version_id,
    immutable_until   = @immutable_until,
    state             = 'committed'
WHERE id = @id
  AND device_id = @device_id
  AND state = 'pending'
RETURNING
    id,
    device_id,
    source_path,
    object_key,
    object_version_id,
    coalesce(size_bytes, 0) AS size_bytes,
    coalesce(checksum, '')  AS checksum,
    encryption,
    state,
    immutable_until,
    created_at;
```

Create `internal/store/queries/select_snapshot_by_id.sql`:

```sql
SELECT
    id,
    device_id,
    source_path,
    object_key,
    object_version_id,
    coalesce(size_bytes, 0) AS size_bytes,
    coalesce(checksum, '')  AS checksum,
    encryption,
    state,
    immutable_until,
    created_at
FROM snapshots
WHERE id = @id
  AND device_id = @device_id;
```

Create `internal/store/queries/list_snapshots.sql`:

```sql
SELECT
    id,
    device_id,
    source_path,
    object_key,
    object_version_id,
    coalesce(size_bytes, 0) AS size_bytes,
    coalesce(checksum, '')  AS checksum,
    encryption,
    state,
    immutable_until,
    created_at
FROM snapshots
WHERE device_id = @device_id
  AND state = 'committed'
ORDER BY created_at DESC;
```

- [ ] **Step 4: Write the store implementation**

Create `internal/store/snapshots.go`:

```go
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/insert_snapshot.sql
var insertSnapshotSQL string

//go:embed queries/set_snapshot_object_key.sql
var setSnapshotObjectKeySQL string

//go:embed queries/commit_snapshot.sql
var commitSnapshotSQL string

//go:embed queries/select_snapshot_by_id.sql
var selectSnapshotByIDSQL string

//go:embed queries/list_snapshots.sql
var listSnapshotsSQL string

// Snapshot is one complete archived copy of a source path.
type Snapshot struct {
	ID             string     `db:"id"`
	DeviceID       string     `db:"device_id"`
	SourcePath     string     `db:"source_path"`
	ObjectKey       string    `db:"object_key"`
	ObjectVersionID string    `db:"object_version_id"`
	SizeBytes      int64      `db:"size_bytes"`
	Checksum       string     `db:"checksum"`
	Encryption     string     `db:"encryption"`
	State          string     `db:"state"`
	ImmutableUntil *time.Time `db:"immutable_until"`
	CreatedAt      time.Time  `db:"created_at"`
}

// CreateSnapshot records a pending snapshot before its bytes are uploaded.
func (s *Store) CreateSnapshot(ctx context.Context, deviceID, sourcePath, objectKey string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, insertSnapshotSQL, pgx.NamedArgs{
		"id":          uuid.NewString(),
		"device_id":   deviceID,
		"source_path": sourcePath,
		"object_key":  objectKey,
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: insert snapshot: %w", err)
	}
	return snap, nil
}

// SetSnapshotObjectKey fills in the object key, which cannot be computed
// until the snapshot id has been generated.
func (s *Store) SetSnapshotObjectKey(ctx context.Context, id, deviceID, objectKey string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, setSnapshotObjectKeySQL, pgx.NamedArgs{
		"id":         id,
		"device_id":  deviceID,
		"object_key": objectKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: set snapshot object key: %w", err)
	}
	return snap, nil
}

// CommitSnapshot marks a pending snapshot committed with its verified size
// and checksum.
func (s *Store) CommitSnapshot(ctx context.Context, id, deviceID string, sizeBytes int64, checksum, objectVersionID string, immutableUntil time.Time) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, commitSnapshotSQL, pgx.NamedArgs{
		"id":                id,
		"device_id":         deviceID,
		"size_bytes":        sizeBytes,
		"checksum":          checksum,
		"object_version_id": objectVersionID,
		"immutable_until":   immutableUntil,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: commit snapshot: %w", err)
	}
	return snap, nil
}

// SnapshotByID loads one snapshot belonging to deviceID.
func (s *Store) SnapshotByID(ctx context.Context, id, deviceID string) (Snapshot, error) {
	snap, err := queryOne[Snapshot](ctx, s.pool, selectSnapshotByIDSQL, pgx.NamedArgs{
		"id":        id,
		"device_id": deviceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("store: select snapshot: %w", err)
	}
	return snap, nil
}

// ListSnapshots returns a device's committed snapshots, newest first.
func (s *Store) ListSnapshots(ctx context.Context, deviceID string) ([]Snapshot, error) {
	list, err := queryAll[Snapshot](ctx, s.pool, listSnapshotsSQL, pgx.NamedArgs{"device_id": deviceID})
	if err != nil {
		return nil, fmt.Errorf("store: list snapshots: %w", err)
	}
	return list, nil
}
```

- [ ] **Step 5: Run the store tests and confirm they pass**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' go test ./internal/store/ -v
```

Expected: PASS.

- [ ] **Step 6: Write the handlers**

Create `internal/server/snapshots.go`:

```go
package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/pem-sh/ward/internal/store"
)

const (
	uploadURLTTL   = 30 * time.Minute
	downloadURLTTL = 30 * time.Minute

	// Server-set and flat, never derived from client-supplied retention: a
	// compliance-mode lock cannot be shortened once written, so a number an
	// API key can influence is a permanent, billable commitment. P5 enforces
	// this at the storage layer; P1 only records it.
	immutabilityWindow = 30 * 24 * time.Hour
)

type beginSnapshotRequest struct {
	SourcePath string `json:"source_path"`
}

type beginSnapshotResponse struct {
	SnapshotID string `json:"snapshot_id"`
	ObjectKey  string `json:"object_key"`
	UploadURL  string `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type snapshotResponse struct {
	SnapshotID     string     `json:"snapshot_id"`
	SourcePath     string     `json:"source_path"`
	SizeBytes      int64      `json:"size_bytes"`
	Checksum       string     `json:"checksum"`
	State          string     `json:"state"`
	ImmutableUntil *time.Time `json:"immutable_until"`
	CreatedAt      time.Time  `json:"created_at"`
}

type finalizeSnapshotRequest struct {
	SizeBytes int64  `json:"size_bytes"`
	Checksum  string `json:"checksum"`
}

type downloadResponse struct {
	DownloadURL string    `json:"download_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func toSnapshotResponse(s store.Snapshot) snapshotResponse {
	return snapshotResponse{
		SnapshotID:     s.ID,
		SourcePath:     s.SourcePath,
		SizeBytes:      s.SizeBytes,
		Checksum:       s.Checksum,
		State:          s.State,
		ImmutableUntil: s.ImmutableUntil,
		CreatedAt:      s.CreatedAt,
	}
}

func (s *Server) handleBeginSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	var req beginSnapshotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}
	sourcePath := strings.TrimSpace(req.SourcePath)
	if sourcePath == "" {
		writeError(w, http.StatusBadRequest, "INVALID_SOURCE_PATH", "source_path is required")
		return
	}

	snap, err := s.store.CreateSnapshot(r.Context(), dev.ID, sourcePath, "")
	if err != nil {
		slog.Error("create snapshot", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not create the snapshot")
		return
	}

	// The key needs the snapshot id, so it is set immediately after insert.
	key := dev.AccountID + "/" + dev.ID + "/" + snap.ID + ".tar.zst"
	snap, err = s.store.SetSnapshotObjectKey(r.Context(), snap.ID, dev.ID, key)
	if err != nil {
		slog.Error("set object key", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not create the snapshot")
		return
	}

	uploadURL, expiresAt, err := s.blobs.PresignPut(r.Context(), key, uploadURLTTL)
	if err != nil {
		slog.Error("presign upload", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not create an upload url")
		return
	}

	writeJSON(w, http.StatusCreated, beginSnapshotResponse{
		SnapshotID: snap.ID,
		ObjectKey:  key,
		UploadURL:  uploadURL,
		ExpiresAt:  expiresAt,
	})
}

func (s *Server) handleFinalizeSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())
	id := r.PathValue("id")

	var req finalizeSnapshotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}

	snap, err := s.store.SnapshotByID(r.Context(), id, dev.ID)
	if err != nil {
		s.writeSnapshotLookupError(w, err, "load snapshot")
		return
	}

	// Independent verification: re-read what was actually stored rather than
	// trusting the numbers the client just reported.
	size, checksum, versionID, err := s.blobs.Verify(r.Context(), snap.ObjectKey)
	if err != nil {
		slog.Error("verify object", "error", err, "snapshot_id", id)
		writeError(w, http.StatusBadRequest, "UPLOAD_NOT_FOUND", "the uploaded object could not be read")
		return
	}
	if size != req.SizeBytes || checksum != req.Checksum {
		slog.Warn("checksum mismatch", "snapshot_id", id,
			"stored_size", size, "claimed_size", req.SizeBytes,
			"stored_checksum", checksum, "claimed_checksum", req.Checksum)
		writeError(w, http.StatusBadRequest, "CHECKSUM_MISMATCH",
			"the stored object does not match the reported size and checksum")
		return
	}

	committed, err := s.store.CommitSnapshot(r.Context(), id, dev.ID, size, checksum, versionID, time.Now().Add(immutabilityWindow))
	if err != nil {
		s.writeSnapshotLookupError(w, err, "commit snapshot")
		return
	}

	writeJSON(w, http.StatusOK, toSnapshotResponse(committed))
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	list, err := s.store.ListSnapshots(r.Context(), dev.ID)
	if err != nil {
		slog.Error("list snapshots", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not list snapshots")
		return
	}

	out := make([]snapshotResponse, 0, len(list))
	for _, snap := range list {
		out = append(out, toSnapshotResponse(snap))
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": out})
}

func (s *Server) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	snap, err := s.store.SnapshotByID(r.Context(), r.PathValue("id"), dev.ID)
	if err != nil {
		s.writeSnapshotLookupError(w, err, "load snapshot")
		return
	}
	if snap.State != "committed" {
		writeError(w, http.StatusConflict, "SNAPSHOT_NOT_COMMITTED", "this snapshot never finished uploading")
		return
	}

	url, expiresAt, err := s.blobs.PresignGet(r.Context(), snap.ObjectKey, snap.ObjectVersionID, downloadURLTTL)
	if err != nil {
		slog.Error("presign download", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "could not create a download url")
		return
	}

	writeJSON(w, http.StatusOK, downloadResponse{DownloadURL: url, ExpiresAt: expiresAt})
}

func (s *Server) writeSnapshotLookupError(w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "SNAPSHOT_NOT_FOUND", "snapshot not found")
		return
	}
	slog.Error(what, "error", err)
	writeError(w, http.StatusInternalServerError, "INTERNAL", "could not access the snapshot")
}
```

- [ ] **Step 7: Wire the blob store into the server**

In `internal/server/server.go`, update the struct, constructor, and routes:

```go
// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store *store.Store
	blobs *blob.Store
}

// New builds a Server over the given store and object store.
func New(st *store.Store, blobs *blob.Store) *Server {
	return &Server{store: st, blobs: blobs}
}

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/signup", s.handleSignup)
	mux.HandleFunc("GET /v1/account", s.requireAuth(s.handleGetAccount))
	mux.HandleFunc("POST /v1/snapshots", s.requireAuth(s.handleBeginSnapshot))
	mux.HandleFunc("POST /v1/snapshots/{id}/finalize", s.requireAuth(s.handleFinalizeSnapshot))
	mux.HandleFunc("GET /v1/snapshots", s.requireAuth(s.handleListSnapshots))
	mux.HandleFunc("GET /v1/snapshots/{id}/download", s.requireAuth(s.handleDownloadSnapshot))
	return mux
}
```

Add `"github.com/pem-sh/ward/internal/blob"` to the imports. Update every existing `New(nil)` call in the server tests to `New(nil, nil)`.

- [ ] **Step 8: Wire blob config into the entrypoint**

In `cmd/ward-server/main.go`, insert before the `ListenAndServe` call:

```go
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
```

and change the handler to `server.New(st, blobs).Routes()`. Add `"github.com/pem-sh/ward/internal/blob"` to the imports; `context` is already there from Task 4.

- [ ] **Step 9: Run the full test suite**

```bash
WARD_TEST_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' WARD_TEST_S3_ENDPOINT=http://localhost:8333 go test ./... -v
```

Expected: PASS.

- [ ] **Step 10: Commit**

```bash
git add internal/store internal/server cmd/ward-server
git commit -m "feat: snapshot upload, finalize, list, and download endpoints"
```

---

## Task 8: Client configuration and credential storage

**Files:**
- Create: `internal/clientconfig/clientconfig.go`, `internal/clientconfig/clientconfig_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `type clientconfig.Config struct { ServerURL, Credential string }`
  - `clientconfig.Dir() (string, error)`
  - `clientconfig.Load() (Config, error)`
  - `clientconfig.SaveCredential(credential string) error`
  - `clientconfig.SaveServerURL(url string) error`
  - `clientconfig.DefaultServerURL` = `"http://localhost:8080"`

Precedence, highest first: `WARD_API_KEY` / `WARD_SERVER` env vars, then the files, then the default. `WARD_CONFIG_DIR` relocates the whole directory — tests use it, and so does the E2E suite in Task 13 to avoid touching a developer's real credentials.

- [ ] **Step 1: Write the failing tests**

Create `internal/clientconfig/clientconfig_test.go`:

```go
package clientconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReturnsDefaultsWhenNothingIsSet(t *testing.T) {
	t.Setenv("WARD_CONFIG_DIR", t.TempDir())
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ServerURL != DefaultServerURL {
		t.Fatalf("ServerURL = %q, want %q", cfg.ServerURL, DefaultServerURL)
	}
	if cfg.Credential != "" {
		t.Fatalf("Credential = %q, want empty", cfg.Credential)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	if err := SaveCredential("ward_0123456789abcdef_secret"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if err := SaveServerURL("https://api.example.com"); err != nil {
		t.Fatalf("SaveServerURL: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Credential != "ward_0123456789abcdef_secret" {
		t.Fatalf("Credential = %q, want the saved value", cfg.Credential)
	}
	if cfg.ServerURL != "https://api.example.com" {
		t.Fatalf("ServerURL = %q, want the saved value", cfg.ServerURL)
	}
}

func TestCredentialFileIsNotWorldReadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)

	if err := SaveCredential("ward_0123456789abcdef_secret"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, "credentials"))
	if err != nil {
		t.Fatalf("stat credentials: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions = %04o, want 0600", perm)
	}
}

func TestEnvironmentOverridesFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	if err := SaveCredential("from-file"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if err := SaveServerURL("https://file.example.com"); err != nil {
		t.Fatalf("SaveServerURL: %v", err)
	}

	t.Setenv("WARD_API_KEY", "from-env")
	t.Setenv("WARD_SERVER", "https://env.example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Credential != "from-env" {
		t.Fatalf("Credential = %q, want the environment value", cfg.Credential)
	}
	if cfg.ServerURL != "https://env.example.com" {
		t.Fatalf("ServerURL = %q, want the environment value", cfg.ServerURL)
	}
}
```

- [ ] **Step 2: Run them and confirm they fail**

```bash
go test ./internal/clientconfig/ -v
```

Expected: FAIL — `undefined: Load`.

- [ ] **Step 3: Write the implementation**

Create `internal/clientconfig/clientconfig.go`:

```go
// Package clientconfig locates and reads the ward CLI's on-disk state.
package clientconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// DefaultServerURL is where the CLI looks when nothing else is configured.
// P1 runs against the local compose stack; this changes when the hosted
// service is deployed.
const DefaultServerURL = "http://localhost:8080"

const (
	credentialFile = "credentials"
	configFile     = "config.json"
)

// Config is the effective client configuration after applying precedence.
type Config struct {
	ServerURL  string
	Credential string
}

// fileConfig is the on-disk shape of config.json.
type fileConfig struct {
	ServerURL string `json:"server_url,omitempty"`
}

// Dir returns the ward configuration directory, creating nothing.
func Dir() (string, error) {
	if dir := os.Getenv("WARD_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "ward"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("clientconfig: locate home directory: %w", err)
	}
	return filepath.Join(home, ".config", "ward"), nil
}

// Load resolves configuration from the environment and the config directory.
// Environment variables win so that agents and CI need no files at all.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Config{}, err
	}

	cfg := Config{ServerURL: DefaultServerURL}

	var onDisk fileConfig
	raw, err := os.ReadFile(filepath.Join(dir, configFile))
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &onDisk); err != nil {
			return Config{}, fmt.Errorf("clientconfig: parse %s: %w", configFile, err)
		}
		if onDisk.ServerURL != "" {
			cfg.ServerURL = onDisk.ServerURL
		}
	case errors.Is(err, fs.ErrNotExist):
		// Fine — no config file yet.
	default:
		return Config{}, fmt.Errorf("clientconfig: read %s: %w", configFile, err)
	}

	credential, err := os.ReadFile(filepath.Join(dir, credentialFile))
	switch {
	case err == nil:
		cfg.Credential = strings.TrimSpace(string(credential))
	case errors.Is(err, fs.ErrNotExist):
		// Fine — not signed up yet.
	default:
		return Config{}, fmt.Errorf("clientconfig: read %s: %w", credentialFile, err)
	}

	if v := os.Getenv("WARD_SERVER"); v != "" {
		cfg.ServerURL = v
	}
	if v := os.Getenv("WARD_API_KEY"); v != "" {
		cfg.Credential = v
	}

	return cfg, nil
}

// SaveCredential writes the machine credential with owner-only permissions.
func SaveCredential(credential string) error {
	dir, err := ensureDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, credentialFile)
	if err := os.WriteFile(path, []byte(credential+"\n"), 0o600); err != nil {
		return fmt.Errorf("clientconfig: write %s: %w", path, err)
	}
	// WriteFile does not narrow the permissions of a file that already
	// exists, so set them explicitly.
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("clientconfig: chmod %s: %w", path, err)
	}
	return nil
}

// SaveServerURL persists the server URL to config.json.
func SaveServerURL(url string) error {
	dir, err := ensureDir()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(fileConfig{ServerURL: url}, "", "  ")
	if err != nil {
		return fmt.Errorf("clientconfig: encode config: %w", err)
	}
	path := filepath.Join(dir, configFile)
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("clientconfig: write %s: %w", path, err)
	}
	return nil
}

func ensureDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("clientconfig: create %s: %w", dir, err)
	}
	return dir, nil
}
```

- [ ] **Step 4: Run the tests and confirm they pass**

```bash
go test ./internal/clientconfig/ -v
```

Expected: PASS, 4 tests.

- [ ] **Step 5: Commit**

```bash
git add internal/clientconfig
git commit -m "feat: client configuration and credential storage"
```

---

## Task 9: API client and `ward signup`

**Files:**
- Create: `internal/client/client.go`, `internal/client/client_test.go`, `internal/cli/root.go`, `internal/cli/signup.go`, `cmd/ward/main.go`
- Modify: `go.mod` (adds cobra)

**Interfaces:**
- Consumes: `clientconfig.Load`, `clientconfig.SaveCredential`, `clientconfig.SaveServerURL`.
- Produces:
  - `client.New(baseURL, credential string) *Client`
  - `type client.APIError struct { StatusCode int; Code, Message string }`
  - `(*client.Client).Signup(ctx context.Context, email, deviceName string) (SignupResult, error)`
  - `(*client.Client).BeginSnapshot(ctx context.Context, sourcePath string) (BeginSnapshotResult, error)`
  - `(*client.Client).FinalizeSnapshot(ctx context.Context, id string, sizeBytes int64, checksum string) (Snapshot, error)`
  - `(*client.Client).ListSnapshots(ctx context.Context) ([]Snapshot, error)`
  - `(*client.Client).DownloadURL(ctx context.Context, id string) (string, error)`
  - `cli.Execute() error`

Tasks 11 and 12 depend on all five client methods, so they are all written here rather than dribbled out per command.

- [ ] **Step 1: Add the dependency**

```bash
go get github.com/spf13/cobra
```

- [ ] **Step 2: Write the failing test**

Create `internal/client/client_test.go`:

```go
package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSignupSendsEmailAndReturnsCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/signup" {
			t.Errorf("path = %q, want /v1/signup", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["email"] != "a@example.com" {
			t.Errorf("email = %q, want a@example.com", body["email"])
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"account_id": "acct", "device_id": "dev",
			"email": "a@example.com", "credential": "ward_0123456789abcdef_s",
		})
	}))
	defer srv.Close()

	got, err := New(srv.URL, "").Signup(context.Background(), "a@example.com", "laptop")
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if got.Credential != "ward_0123456789abcdef_s" {
		t.Fatalf("Credential = %q, want the server's value", got.Credential)
	}
}

func TestAuthenticatedRequestsSendBearerToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer tok")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": []any{}})
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "tok").ListSnapshots(context.Background()); err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
}

func TestAPIErrorsAreStructured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "UNAUTHORIZED", "message": "nope"},
		})
	}))
	defer srv.Close()

	_, err := New(srv.URL, "tok").ListSnapshots(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *APIError", err)
	}
	if apiErr.Code != "UNAUTHORIZED" || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("APIError = %+v, want code UNAUTHORIZED and status 401", apiErr)
	}
}
```

- [ ] **Step 3: Run it and confirm it fails**

```bash
go test ./internal/client/ -v
```

Expected: FAIL — `undefined: New`.

- [ ] **Step 4: Write the client**

Create `internal/client/client.go`:

```go
// Package client is a typed HTTP client for the ward API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to a ward server as one device.
type Client struct {
	baseURL    string
	credential string
	http       *http.Client
}

// New builds a Client. An empty credential is valid for signup only.
func New(baseURL, credential string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		credential: credential,
		http:       &http.Client{Timeout: 60 * time.Second},
	}
}

// APIError is a structured error response from the server.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("ward api: %s: %s (http %d)", e.Code, e.Message, e.StatusCode)
}

// SignupResult is the response to a successful signup.
type SignupResult struct {
	AccountID  string `json:"account_id"`
	DeviceID   string `json:"device_id"`
	Email      string `json:"email"`
	Credential string `json:"credential"`
}

// BeginSnapshotResult carries the presigned URL for a pending snapshot.
type BeginSnapshotResult struct {
	SnapshotID string    `json:"snapshot_id"`
	ObjectKey  string    `json:"object_key"`
	UploadURL  string    `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Snapshot is a stored snapshot as the API reports it.
type Snapshot struct {
	SnapshotID string    `json:"snapshot_id"`
	SourcePath string    `json:"source_path"`
	SizeBytes  int64     `json:"size_bytes"`
	Checksum   string    `json:"checksum"`
	State      string    `json:"state"`
	CreatedAt  time.Time `json:"created_at"`
}

// Signup creates an account and returns its one-time machine credential.
func (c *Client) Signup(ctx context.Context, email, deviceName string) (SignupResult, error) {
	var out SignupResult
	err := c.do(ctx, http.MethodPost, "/v1/signup",
		map[string]string{"email": email, "device_name": deviceName}, &out)
	return out, err
}

// BeginSnapshot registers a pending snapshot and returns where to upload it.
func (c *Client) BeginSnapshot(ctx context.Context, sourcePath string) (BeginSnapshotResult, error) {
	var out BeginSnapshotResult
	err := c.do(ctx, http.MethodPost, "/v1/snapshots",
		map[string]string{"source_path": sourcePath}, &out)
	return out, err
}

// FinalizeSnapshot commits an uploaded snapshot. The server re-reads the
// object and rejects the call if these numbers do not match what it finds.
func (c *Client) FinalizeSnapshot(ctx context.Context, id string, sizeBytes int64, checksum string) (Snapshot, error) {
	var out Snapshot
	err := c.do(ctx, http.MethodPost, "/v1/snapshots/"+id+"/finalize",
		map[string]any{"size_bytes": sizeBytes, "checksum": checksum}, &out)
	return out, err
}

// ListSnapshots returns this device's committed snapshots, newest first.
func (c *Client) ListSnapshots(ctx context.Context) ([]Snapshot, error) {
	var out struct {
		Snapshots []Snapshot `json:"snapshots"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/snapshots", nil, &out); err != nil {
		return nil, err
	}
	return out.Snapshots, nil
}

// DownloadURL returns a presigned URL for a snapshot's archive.
func (c *Client) DownloadURL(ctx context.Context, id string) (string, error) {
	var out struct {
		DownloadURL string `json:"download_url"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/snapshots/"+id+"/download", nil, &out); err != nil {
		return "", err
	}
	return out.DownloadURL, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("client: encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("client: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.credential != "" {
		req.Header.Set("Authorization", "Bearer "+c.credential)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("client: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return decodeAPIError(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("client: decode %s %s response: %w", method, path, err)
	}
	return nil
}

func decodeAPIError(resp *http.Response) error {
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	// A non-JSON body (a proxy error page, say) still has to produce a
	// usable error, so decode failures fall through to the defaults.
	_ = json.NewDecoder(resp.Body).Decode(&envelope)

	apiErr := &APIError{
		StatusCode: resp.StatusCode,
		Code:       envelope.Error.Code,
		Message:    envelope.Error.Message,
	}
	if apiErr.Code == "" {
		apiErr.Code = "UNKNOWN"
		apiErr.Message = resp.Status
	}
	return apiErr
}
```

- [ ] **Step 5: Run the tests and confirm they pass**

```bash
go test ./internal/client/ -v
```

Expected: PASS, 3 tests.

- [ ] **Step 6: Write the CLI root**

Create `internal/cli/root.go`:

```go
// Package cli implements the ward command-line interface.
package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/client"
	"github.com/pem-sh/ward/internal/clientconfig"
	"github.com/spf13/cobra"
)

// Execute runs the ward CLI.
func Execute() error {
	root := &cobra.Command{
		Use:           "ward",
		Short:         "Super simple backups",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newSignupCommand(), newBackupCommand(), newRestoreCommand())
	return root.Execute()
}

// authenticatedClient builds a client from saved configuration, failing
// clearly when the machine has not been signed up yet.
func authenticatedClient() (*client.Client, error) {
	cfg, err := clientconfig.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Credential == "" {
		return nil, fmt.Errorf("no credential found: run `ward signup --email you@example.com` first, or set WARD_API_KEY")
	}
	return client.New(cfg.ServerURL, cfg.Credential), nil
}
```

- [ ] **Step 7: Write the signup command**

Create `internal/cli/signup.go`:

```go
package cli

import (
	"fmt"
	"os"

	"github.com/pem-sh/ward/internal/client"
	"github.com/pem-sh/ward/internal/clientconfig"
	"github.com/spf13/cobra"
)

func newSignupCommand() *cobra.Command {
	var email, deviceName, server string

	cmd := &cobra.Command{
		Use:   "signup",
		Short: "Create a ward account and issue this machine's credential",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := clientconfig.Load()
			if err != nil {
				return err
			}
			if server != "" {
				cfg.ServerURL = server
			}

			if deviceName == "" {
				host, err := os.Hostname()
				if err != nil {
					host = "unnamed-device"
				}
				deviceName = host
			}

			result, err := client.New(cfg.ServerURL, "").Signup(cmd.Context(), email, deviceName)
			if err != nil {
				return err
			}

			if err := clientconfig.SaveCredential(result.Credential); err != nil {
				return err
			}
			if err := clientconfig.SaveServerURL(cfg.ServerURL); err != nil {
				return err
			}

			dir, err := clientconfig.Dir()
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Account created for %s\n", result.Email)
			fmt.Fprintf(cmd.OutOrStdout(), "Credential saved to %s\n", dir)
			return nil
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "email address for the account (required)")
	cmd.Flags().StringVar(&deviceName, "device-name", "", "name for this device (defaults to the hostname)")
	cmd.Flags().StringVar(&server, "server", "", "ward server URL (defaults to $WARD_SERVER or "+clientconfig.DefaultServerURL+")")
	_ = cmd.MarkFlagRequired("email")

	return cmd
}
```

- [ ] **Step 8: Write the CLI entrypoint**

Create `cmd/ward/main.go`:

```go
package main

import (
	"fmt"
	"os"

	"github.com/pem-sh/ward/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		// P1 uses a single failure code. P7 introduces the full set
		// (1 partial, 2 config, 3 auth, 4 quota).
		os.Exit(1)
	}
}
```

`newBackupCommand` and `newRestoreCommand` do not exist yet, so the package will not compile until Tasks 11 and 12. Add temporary stubs to `internal/cli/root.go` so this task builds and commits on its own:

```go
// Temporary stubs, replaced in Tasks 11 and 12.
func newBackupCommand() *cobra.Command {
	return &cobra.Command{Use: "backup", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
}

func newRestoreCommand() *cobra.Command {
	return &cobra.Command{Use: "restore", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
}
```

- [ ] **Step 9: Verify signup works against the live server**

```bash
docker compose up -d --wait postgres seaweedfs s3-init
WARD_DATABASE_URL='postgres://ward:ward@localhost:5432/ward?sslmode=disable' \
  WARD_S3_ENDPOINT=http://localhost:8333 WARD_S3_BUCKET=ward-snapshots \
  WARD_S3_ACCESS_KEY_ID=wardlocal WARD_S3_SECRET_ACCESS_KEY=wardlocalsecret \
  go run ./cmd/ward-server &
sleep 2
WARD_CONFIG_DIR=/tmp/ward-manual go run ./cmd/ward signup --email you@example.com
cat /tmp/ward-manual/credentials
kill %1
```

Expected: `Account created for you@example.com`, and a credential file starting with `ward_`.

- [ ] **Step 10: Commit**

```bash
git add internal/client internal/cli cmd/ward go.mod go.sum
git commit -m "feat: ward api client and signup command"
```

---

## Task 10: Archive packing and unpacking

**Files:**
- Create: `internal/archive/archive.go`, `internal/archive/archive_test.go`
- Modify: `go.mod` (adds klauspost/compress)

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `archive.PackFile(dst io.Writer, path string) (sha256hex string, size int64, err error)` — the returned size and checksum describe the **compressed** stream, which is exactly what the server recomputes at finalize
  - `archive.Unpack(src io.Reader, destDir string) error`

- [ ] **Step 1: Add the dependency**

```bash
go get github.com/klauspost/compress/zstd
```

- [ ] **Step 2: Write the failing tests**

Create `internal/archive/archive_test.go`:

```go
package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestPackFileThenUnpackRoundTrips(t *testing.T) {
	src := filepath.Join(t.TempDir(), "hello.txt")
	want := []byte("ward round trip contents\n")
	if err := os.WriteFile(src, want, 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	var buf bytes.Buffer
	checksum, size, err := PackFile(&buf, src)
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}
	if size != int64(buf.Len()) {
		t.Fatalf("reported size %d, want %d", size, buf.Len())
	}
	sum := sha256.Sum256(buf.Bytes())
	if checksum != hex.EncodeToString(sum[:]) {
		t.Fatalf("reported checksum %q does not match the archive bytes", checksum)
	}

	dest := t.TempDir()
	if err := Unpack(bytes.NewReader(buf.Bytes()), dest); err != nil {
		t.Fatalf("Unpack: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

func TestPackFileRejectsDirectories(t *testing.T) {
	var buf bytes.Buffer

	if _, _, err := PackFile(&buf, t.TempDir()); err == nil {
		t.Fatal("PackFile on a directory returned nil error; P1 handles single files only")
	}
}

func TestPackFileRejectsMissingPath(t *testing.T) {
	var buf bytes.Buffer

	if _, _, err := PackFile(&buf, filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Fatal("PackFile on a missing path returned nil error")
	}
}

func TestUnpackRejectsPathTraversal(t *testing.T) {
	// A hand-built archive whose entry name escapes the destination. Data
	// that round-tripped through storage is untrusted on the way back.
	var buf bytes.Buffer
	if err := writeTraversalArchive(&buf); err != nil {
		t.Fatalf("build archive: %v", err)
	}

	dest := t.TempDir()
	if err := Unpack(bytes.NewReader(buf.Bytes()), dest); err != nil {
		t.Fatalf("Unpack: %v", err)
	}

	// The entry must have been clamped inside dest, not written above it.
	if _, err := os.Stat(filepath.Join(dest, "escaped.txt")); err != nil {
		t.Fatalf("expected the entry to be clamped into the destination: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escaped.txt")); err == nil {
		t.Fatal("entry escaped the destination directory")
	}
}
```

- [ ] **Step 3: Add the test helper**

Append to `internal/archive/archive_test.go`:

```go
func writeTraversalArchive(buf *bytes.Buffer) error {
	zw, err := zstd.NewWriter(buf)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)

	body := []byte("escaped")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "../../escaped.txt",
		Mode:     0o644,
		Size:     int64(len(body)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		return err
	}
	if _, err := tw.Write(body); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}
```

Add `"archive/tar"` and `"github.com/klauspost/compress/zstd"` to the test file's imports.

- [ ] **Step 4: Run them and confirm they fail**

```bash
go test ./internal/archive/ -v
```

Expected: FAIL — `undefined: PackFile`.

- [ ] **Step 5: Write the implementation**

Create `internal/archive/archive.go`:

```go
// Package archive packs backup targets into tar.zst streams and unpacks them.
package archive

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// PackFile writes path into dst as a tar.zst archive holding a single entry
// named after the file's base name.
//
// The returned checksum and size describe the compressed stream, not the
// source file. They are what the client reports at finalize and what the
// server independently recomputes from the stored object.
//
// P1 handles single regular files. P2 generalizes this to directories.
func PackFile(dst io.Writer, path string) (string, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", 0, fmt.Errorf("archive: stat %s: %w", path, err)
	}
	if info.IsDir() {
		return "", 0, fmt.Errorf("archive: %s is a directory; P1 backs up single files only", path)
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("archive: %s is not a regular file", path)
	}

	src, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("archive: open %s: %w", path, err)
	}
	defer func() { _ = src.Close() }()

	hasher := sha256.New()
	counter := &countingWriter{}

	zw, err := zstd.NewWriter(io.MultiWriter(dst, hasher, counter))
	if err != nil {
		return "", 0, fmt.Errorf("archive: create zstd writer: %w", err)
	}
	tw := tar.NewWriter(zw)

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return "", 0, fmt.Errorf("archive: build tar header for %s: %w", path, err)
	}
	header.Name = filepath.Base(path)

	if err := tw.WriteHeader(header); err != nil {
		return "", 0, fmt.Errorf("archive: write tar header: %w", err)
	}
	if _, err := io.Copy(tw, src); err != nil {
		return "", 0, fmt.Errorf("archive: copy %s: %w", path, err)
	}
	if err := tw.Close(); err != nil {
		return "", 0, fmt.Errorf("archive: close tar writer: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", 0, fmt.Errorf("archive: close zstd writer: %w", err)
	}

	return hex.EncodeToString(hasher.Sum(nil)), counter.n, nil
}

// Unpack extracts a tar.zst stream into destDir.
func Unpack(src io.Reader, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("archive: create %s: %w", destDir, err)
	}

	zr, err := zstd.NewReader(src)
	if err != nil {
		return fmt.Errorf("archive: create zstd reader: %w", err)
	}
	defer zr.Close()

	tr := tar.NewReader(zr)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("archive: read tar entry: %w", err)
		}

		target := safeJoin(destDir, header.Name)

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, header.FileInfo().Mode()); err != nil {
				return fmt.Errorf("archive: create directory %s: %w", target, err)
			}
		case tar.TypeReg:
			if err := writeEntry(tr, target, header.FileInfo().Mode()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive: unsupported tar entry type %q for %s", header.Typeflag, header.Name)
		}
	}
}

func writeEntry(src io.Reader, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("archive: create parent of %s: %w", target, err)
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("archive: create %s: %w", target, err)
	}
	if _, err := io.Copy(f, src); err != nil {
		_ = f.Close()
		return fmt.Errorf("archive: write %s: %w", target, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("archive: close %s: %w", target, err)
	}
	return nil
}

// safeJoin clamps an archive entry name inside destDir. Rooting the name at
// "/" before cleaning collapses any leading "../" segments, so a hostile
// entry lands inside the destination rather than above it.
func safeJoin(destDir, name string) string {
	cleaned := filepath.Clean("/" + strings.ReplaceAll(name, `\`, "/"))
	return filepath.Join(destDir, cleaned)
}
```

- [ ] **Step 6: Run the tests and confirm they pass**

```bash
go test ./internal/archive/ -v
```

Expected: PASS, 4 tests.

- [ ] **Step 7: Commit**

```bash
git add internal/archive go.mod go.sum
git commit -m "feat: tar.zst archive packing and unpacking"
```

---

## Task 11: `ward backup`

The upload sequence lives in `internal/backup`, not in the cobra command, so it can be tested against a fake API and a fake object store.

**Files:**
- Create: `internal/backup/backup.go`, `internal/backup/backup_test.go`, `internal/cli/backup.go`
- Modify: `internal/cli/root.go` (drops the backup stub)

**Interfaces:**
- Consumes: `archive.PackFile`, `client.BeginSnapshotResult`, `client.Snapshot`.
- Produces:
  - `type backup.API interface { BeginSnapshot(context.Context, string) (client.BeginSnapshotResult, error); FinalizeSnapshot(context.Context, string, int64, string) (client.Snapshot, error) }`
  - `backup.Run(ctx context.Context, api API, httpClient *http.Client, sourcePath string) (client.Snapshot, error)`

- [ ] **Step 1: Write the failing test**

Create `internal/backup/backup_test.go`:

```go
package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pem-sh/ward/internal/client"
)

// fakeAPI records what Run reports and hands back a presigned URL pointing
// at a stand-in object store.
type fakeAPI struct {
	uploadURL string

	beganWithPath string
	finalizedID   string
	finalizedSize int64
	finalizedSum  string
}

func (f *fakeAPI) BeginSnapshot(_ context.Context, sourcePath string) (client.BeginSnapshotResult, error) {
	f.beganWithPath = sourcePath
	return client.BeginSnapshotResult{SnapshotID: "snap-1", UploadURL: f.uploadURL}, nil
}

func (f *fakeAPI) FinalizeSnapshot(_ context.Context, id string, sizeBytes int64, checksum string) (client.Snapshot, error) {
	f.finalizedID, f.finalizedSize, f.finalizedSum = id, sizeBytes, checksum
	return client.Snapshot{SnapshotID: id, SizeBytes: sizeBytes, Checksum: checksum, State: "committed"}, nil
}

func TestRunUploadsAndFinalizesWithVerifiableNumbers(t *testing.T) {
	source := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(source, []byte("some precious bytes"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	var uploaded []byte
	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upload body: %v", err)
		}
		uploaded = body
	}))
	defer objectStore.Close()

	api := &fakeAPI{uploadURL: objectStore.URL}

	snap, err := Run(context.Background(), api, objectStore.Client(), source)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if snap.State != "committed" {
		t.Fatalf("State = %q, want committed", snap.State)
	}
	if !filepath.IsAbs(api.beganWithPath) {
		t.Fatalf("BeginSnapshot got %q, want an absolute path", api.beganWithPath)
	}
	if api.finalizedID != "snap-1" {
		t.Fatalf("finalized id = %q, want snap-1", api.finalizedID)
	}

	// The reported numbers must describe the bytes that actually arrived —
	// this is precisely what the server re-checks at finalize.
	if api.finalizedSize != int64(len(uploaded)) {
		t.Fatalf("reported size %d, but %d bytes were uploaded", api.finalizedSize, len(uploaded))
	}
	sum := sha256.Sum256(uploaded)
	if api.finalizedSum != hex.EncodeToString(sum[:]) {
		t.Fatalf("reported checksum does not match the uploaded bytes")
	}
}

func TestRunFailsWhenTheObjectStoreRejectsTheUpload(t *testing.T) {
	source := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(source, []byte("bytes"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer objectStore.Close()

	api := &fakeAPI{uploadURL: objectStore.URL}

	if _, err := Run(context.Background(), api, objectStore.Client(), source); err == nil {
		t.Fatal("Run returned nil error after a rejected upload")
	}
	if api.finalizedID != "" {
		t.Fatal("Run finalized the snapshot despite the upload failing")
	}
}

func TestRunFailsOnMissingSource(t *testing.T) {
	api := &fakeAPI{uploadURL: "http://unused.invalid"}

	if _, err := Run(context.Background(), api, http.DefaultClient, filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Fatal("Run returned nil error for a missing source file")
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

```bash
go test ./internal/backup/ -v
```

Expected: FAIL — `undefined: Run`.

- [ ] **Step 3: Write the implementation**

Create `internal/backup/backup.go`:

```go
// Package backup performs one backup run: pack, upload, finalize.
package backup

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// API is the slice of the ward API a backup run needs.
type API interface {
	BeginSnapshot(ctx context.Context, sourcePath string) (client.BeginSnapshotResult, error)
	FinalizeSnapshot(ctx context.Context, id string, sizeBytes int64, checksum string) (client.Snapshot, error)
}

// Run backs up sourcePath and returns the committed snapshot.
//
// The archive is staged to a temp file rather than buffered in memory: the
// PUT needs a known content length, and P2 targets outgrow RAM.
func Run(ctx context.Context, api API, httpClient *http.Client, sourcePath string) (client.Snapshot, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: resolve %s: %w", sourcePath, err)
	}

	staged, err := os.CreateTemp("", "ward-snapshot-*.tar.zst")
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: create staging file: %w", err)
	}
	defer func() {
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()

	checksum, size, err := archive.PackFile(staged, abs)
	if err != nil {
		return client.Snapshot{}, err
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return client.Snapshot{}, fmt.Errorf("backup: rewind staging file: %w", err)
	}

	begun, err := api.BeginSnapshot(ctx, abs)
	if err != nil {
		return client.Snapshot{}, err
	}

	if err := upload(ctx, httpClient, begun.UploadURL, staged, size); err != nil {
		return client.Snapshot{}, err
	}

	return api.FinalizeSnapshot(ctx, begun.SnapshotID, size, checksum)
}

func upload(ctx context.Context, httpClient *http.Client, url string, body io.Reader, size int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, body)
	if err != nil {
		return fmt.Errorf("backup: build upload request: %w", err)
	}
	// Presigned PUTs require an exact length; chunked encoding is rejected.
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/zstd")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("backup: upload: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("backup: upload failed with http %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}
```

- [ ] **Step 4: Run the tests and confirm they pass**

```bash
go test ./internal/backup/ -v
```

Expected: PASS, 3 tests.

- [ ] **Step 5: Write the command**

Create `internal/cli/backup.go`:

```go
package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/backup"
	"github.com/spf13/cobra"
)

func newBackupCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "backup <path>",
		Short: "Back up a file now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := authenticatedClient()
			if err != nil {
				return err
			}

			snap, err := backup.Run(cmd.Context(), api, nil, args[0])
			if err != nil {
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Backed up %s\n", args[0])
			fmt.Fprintf(cmd.OutOrStdout(), "  snapshot %s (%d bytes)\n", snap.SnapshotID, snap.SizeBytes)
			return nil
		},
	}
}
```

- [ ] **Step 6: Delete the backup stub**

Remove `newBackupCommand` from `internal/cli/root.go`, leaving the restore stub in place.

- [ ] **Step 7: Run the whole suite**

```bash
go test ./... 2>&1 | grep -v '^ok\|no test files'
```

Expected: no output (every package passes or is skipped).

- [ ] **Step 8: Commit**

```bash
git add internal/backup internal/cli
git commit -m "feat: ward backup command"
```

---

## Task 12: `ward restore`

**Files:**
- Create: `internal/restore/restore.go`, `internal/restore/restore_test.go`, `internal/cli/restore.go`
- Modify: `internal/cli/root.go` (drops the restore stub)

**Interfaces:**
- Consumes: `archive.Unpack`, `client.Snapshot`.
- Produces:
  - `type restore.API interface { ListSnapshots(context.Context) ([]client.Snapshot, error); DownloadURL(context.Context, string) (string, error) }`
  - `restore.Run(ctx context.Context, api API, httpClient *http.Client, snapshotID, outDir string) (client.Snapshot, error)` — an empty `snapshotID` restores the newest snapshot

Restore verifies the downloaded archive against the snapshot's recorded size and checksum **before** unpacking. A truncated download must not be allowed to overwrite good local files with a partial restore.

- [ ] **Step 1: Write the failing test**

Create `internal/restore/restore_test.go`:

```go
package restore

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// buildArchive packs a one-file archive and returns its bytes, checksum, size.
func buildArchive(t *testing.T, name string, contents []byte) ([]byte, string, int64) {
	t.Helper()

	src := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(src, contents, 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	var buf bytes.Buffer
	checksum, size, err := archive.PackFile(&buf, src)
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}
	return buf.Bytes(), checksum, size
}

type fakeAPI struct {
	snapshots []client.Snapshot
	url       string

	askedFor string
}

func (f *fakeAPI) ListSnapshots(context.Context) ([]client.Snapshot, error) {
	return f.snapshots, nil
}

func (f *fakeAPI) DownloadURL(_ context.Context, id string) (string, error) {
	f.askedFor = id
	return f.url, nil
}

func TestRunRestoresNewestSnapshotByDefault(t *testing.T) {
	want := []byte("restored contents")
	body, checksum, size := buildArchive(t, "data.txt", want)

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url: objectStore.URL,
		snapshots: []client.Snapshot{
			{SnapshotID: "newest", SizeBytes: size, Checksum: checksum, State: "committed"},
			{SnapshotID: "older", SizeBytes: size, Checksum: checksum, State: "committed"},
		},
	}

	out := t.TempDir()
	snap, err := Run(context.Background(), api, objectStore.Client(), "", out)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if snap.SnapshotID != "newest" {
		t.Fatalf("restored %q, want the newest snapshot", snap.SnapshotID)
	}
	if api.askedFor != "newest" {
		t.Fatalf("requested download for %q, want newest", api.askedFor)
	}

	got, err := os.ReadFile(filepath.Join(out, "data.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

func TestRunRestoresRequestedSnapshot(t *testing.T) {
	body, checksum, size := buildArchive(t, "data.txt", []byte("x"))

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url: objectStore.URL,
		snapshots: []client.Snapshot{
			{SnapshotID: "newest", SizeBytes: size, Checksum: checksum, State: "committed"},
			{SnapshotID: "older", SizeBytes: size, Checksum: checksum, State: "committed"},
		},
	}

	if _, err := Run(context.Background(), api, objectStore.Client(), "older", t.TempDir()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if api.askedFor != "older" {
		t.Fatalf("requested download for %q, want older", api.askedFor)
	}
}

func TestRunRejectsCorruptedDownloadWithoutWritingFiles(t *testing.T) {
	body, checksum, size := buildArchive(t, "data.txt", []byte("original"))

	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One flipped byte: valid length, wrong content.
		corrupted := append([]byte(nil), body...)
		corrupted[len(corrupted)-1] ^= 0xff
		_, _ = w.Write(corrupted)
	}))
	defer objectStore.Close()

	api := &fakeAPI{
		url:       objectStore.URL,
		snapshots: []client.Snapshot{{SnapshotID: "s1", SizeBytes: size, Checksum: checksum, State: "committed"}},
	}

	out := t.TempDir()
	if _, err := Run(context.Background(), api, objectStore.Client(), "", out); err == nil {
		t.Fatal("Run returned nil error for a corrupted archive")
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("output directory has %d entries, want 0 — nothing may be written on a failed verify", len(entries))
	}
}

func TestRunFailsWhenThereAreNoSnapshots(t *testing.T) {
	api := &fakeAPI{url: "http://unused.invalid"}

	if _, err := Run(context.Background(), api, http.DefaultClient, "", t.TempDir()); err == nil {
		t.Fatal("Run returned nil error when the device has no snapshots")
	}
}

func TestRunFailsForUnknownSnapshotID(t *testing.T) {
	api := &fakeAPI{
		url:       "http://unused.invalid",
		snapshots: []client.Snapshot{{SnapshotID: "s1", State: "committed"}},
	}

	if _, err := Run(context.Background(), api, http.DefaultClient, "nope", t.TempDir()); err == nil {
		t.Fatal("Run returned nil error for an unknown snapshot id")
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

```bash
go test ./internal/restore/ -v
```

Expected: FAIL — `undefined: Run`.

- [ ] **Step 3: Write the implementation**

Create `internal/restore/restore.go`:

```go
// Package restore downloads a snapshot and unpacks it.
package restore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/archive"
	"github.com/pem-sh/ward/internal/client"
)

// API is the slice of the ward API a restore needs.
type API interface {
	ListSnapshots(ctx context.Context) ([]client.Snapshot, error)
	DownloadURL(ctx context.Context, id string) (string, error)
}

// Run restores a snapshot into outDir. An empty snapshotID picks the newest.
func Run(ctx context.Context, api API, httpClient *http.Client, snapshotID, outDir string) (client.Snapshot, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	snap, err := resolve(ctx, api, snapshotID)
	if err != nil {
		return client.Snapshot{}, err
	}

	url, err := api.DownloadURL(ctx, snap.SnapshotID)
	if err != nil {
		return client.Snapshot{}, err
	}

	staged, err := os.CreateTemp("", "ward-restore-*.tar.zst")
	if err != nil {
		return client.Snapshot{}, fmt.Errorf("restore: create staging file: %w", err)
	}
	defer func() {
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()

	size, checksum, err := download(ctx, httpClient, url, staged)
	if err != nil {
		return client.Snapshot{}, err
	}

	// Verify before unpacking. A truncated or corrupted download must never
	// overwrite good local files with a partial restore.
	if size != snap.SizeBytes || checksum != snap.Checksum {
		return client.Snapshot{}, fmt.Errorf(
			"restore: snapshot %s failed verification: got %d bytes / %s, want %d bytes / %s",
			snap.SnapshotID, size, checksum, snap.SizeBytes, snap.Checksum)
	}

	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return client.Snapshot{}, fmt.Errorf("restore: rewind staging file: %w", err)
	}
	if err := archive.Unpack(staged, outDir); err != nil {
		return client.Snapshot{}, err
	}

	return snap, nil
}

func resolve(ctx context.Context, api API, snapshotID string) (client.Snapshot, error) {
	list, err := api.ListSnapshots(ctx)
	if err != nil {
		return client.Snapshot{}, err
	}
	if len(list) == 0 {
		return client.Snapshot{}, errors.New("restore: this device has no snapshots yet")
	}
	if snapshotID == "" {
		// ListSnapshots is newest-first.
		return list[0], nil
	}
	for _, snap := range list {
		if snap.SnapshotID == snapshotID {
			return snap, nil
		}
	}
	return client.Snapshot{}, fmt.Errorf("restore: snapshot %s not found", snapshotID)
}

func download(ctx context.Context, httpClient *http.Client, url string, dst io.Writer) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", fmt.Errorf("restore: build download request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("restore: download: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return 0, "", fmt.Errorf("restore: download failed with http %d", resp.StatusCode)
	}

	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(dst, hasher), resp.Body)
	if err != nil {
		return 0, "", fmt.Errorf("restore: read download: %w", err)
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}
```

- [ ] **Step 4: Run the tests and confirm they pass**

```bash
go test ./internal/restore/ -v
```

Expected: PASS, 5 tests.

- [ ] **Step 5: Write the command**

Create `internal/cli/restore.go`:

```go
package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/restore"
	"github.com/spf13/cobra"
)

func newRestoreCommand() *cobra.Command {
	var snapshotID, out string

	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore a snapshot",
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := authenticatedClient()
			if err != nil {
				return err
			}

			snap, err := restore.Run(cmd.Context(), api, nil, snapshotID, out)
			if err != nil {
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Restored snapshot %s to %s\n", snap.SnapshotID, out)
			fmt.Fprintf(cmd.OutOrStdout(), "  original path %s\n", snap.SourcePath)
			return nil
		},
	}

	cmd.Flags().StringVar(&snapshotID, "snapshot", "", "snapshot to restore (defaults to the most recent)")
	cmd.Flags().StringVar(&out, "out", ".", "directory to restore into")

	return cmd
}
```

- [ ] **Step 6: Delete the restore stub**

Remove `newRestoreCommand` and the now-unused stub comment from `internal/cli/root.go`.

- [ ] **Step 7: Run the whole suite**

```bash
go test ./...
```

Expected: PASS across all packages.

- [ ] **Step 8: Commit**

```bash
git add internal/restore internal/cli
git commit -m "feat: ward restore command with archive verification"
```

---

## Task 13: The end-to-end proof

The exit criterion for all of P1. Everything before this passed in isolation; this is the first time the real binaries, a real server in a container, real Postgres, and real object storage prove the round trip together.

**Files:**
- Create: `Dockerfile`, `Makefile`, `test/e2e/roundtrip_test.go`
- Modify: `docker-compose.yml` (adds `ward-server`), `README.md`

**Interfaces:**
- Consumes: every prior task.
- Produces: `make e2e`.

- [ ] **Step 1: Write the Dockerfile**

The `golang:` tag must be at least the `go` directive in `go.mod`. If Task 1 wrote something other than 1.26, match it here.

```dockerfile
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/ward-server ./cmd/ward-server

FROM alpine:3.20
RUN adduser -D -u 10001 ward
COPY --from=build /out/ward-server /usr/local/bin/ward-server
USER ward
EXPOSE 8080
ENTRYPOINT ["ward-server"]
```

- [ ] **Step 2: Add ward-server to `docker-compose.yml`**

Append to the `services` block. `WARD_S3_PRESIGN_ENDPOINT` is the whole reason `blob` takes two endpoints: the server reaches the store at `seaweedfs:8333`, but presigned URLs must be signed for `localhost:8333` because the `ward` CLI runs on the host.

```yaml
  ward-server:
    build: .
    depends_on:
      postgres:
        condition: service_healthy
      seaweedfs:
        condition: service_healthy
      s3-init:
        condition: service_completed_successfully
    environment:
      WARD_LISTEN_ADDR: ":8080"
      WARD_DATABASE_URL: "postgres://ward:ward@postgres:5432/ward?sslmode=disable"
      WARD_S3_ENDPOINT: "http://seaweedfs:8333"
      WARD_S3_PRESIGN_ENDPOINT: "http://localhost:8333"
      WARD_S3_REGION: "us-east-1"
      WARD_S3_BUCKET: "ward-snapshots"
      WARD_S3_ACCESS_KEY_ID: "wardlocal"
      WARD_S3_SECRET_ACCESS_KEY: "wardlocalsecret"
    ports:
      - "8080:8080"
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:8080/v1/health"]
      interval: 2s
      timeout: 3s
      retries: 30
```

- [ ] **Step 3: Write the Makefile**

Recipe lines must be indented with real tabs.

```make
DB_URL ?= postgres://ward:ward@localhost:5432/ward?sslmode=disable
S3_URL ?= http://localhost:8333

.PHONY: up down build test e2e

up:
	docker compose up -d --build --wait

down:
	docker compose down -v

build:
	go build -o bin/ward ./cmd/ward
	go build -o bin/ward-server ./cmd/ward-server

test:
	WARD_TEST_DATABASE_URL="$(DB_URL)" WARD_TEST_S3_ENDPOINT="$(S3_URL)" go test ./...

e2e: up
	go test -tags e2e -count=1 -v ./test/e2e/
```

- [ ] **Step 4: Write the end-to-end test**

Create `test/e2e/roundtrip_test.go`:

```go
//go:build e2e

// Package e2e proves the full ward round trip against a running stack.
//
// Run it with `make e2e`, which brings up docker compose first. It shells out
// to the real ward binary rather than calling packages directly — the point
// is to exercise what a user actually runs.
package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const serverURL = "http://localhost:8080"

// runWard executes the ward binary with an isolated config directory so the
// test never reads or writes a developer's real credentials.
func runWard(t *testing.T, binary, configDir string, args ...string) string {
	t.Helper()

	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(),
		"WARD_CONFIG_DIR="+configDir,
		"WARD_SERVER="+serverURL,
		"WARD_API_KEY=", // never inherit a real credential
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("ward %s failed: %v\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

func buildWard(t *testing.T) string {
	t.Helper()

	binary := filepath.Join(t.TempDir(), "ward")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/ward")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build ward: %v\n%s", err, out)
	}
	return binary
}

// TestSignupBackupRestoreRoundTrip is P1's exit criterion.
func TestSignupBackupRestoreRoundTrip(t *testing.T) {
	binary := buildWard(t)
	configDir := t.TempDir()

	source := filepath.Join(t.TempDir(), "precious.txt")
	want := []byte("the bytes that must survive\n")
	if err := os.WriteFile(source, want, 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	signupOut := runWard(t, binary, configDir, "signup", "--email", "e2e@example.com")
	if !strings.Contains(signupOut, "Account created") {
		t.Fatalf("signup output = %q, want a confirmation", signupOut)
	}

	credential, err := os.ReadFile(filepath.Join(configDir, "credentials"))
	if err != nil {
		t.Fatalf("read stored credential: %v", err)
	}
	if !strings.HasPrefix(string(credential), "ward_") {
		t.Fatalf("stored credential = %q, want a ward_ prefix", credential)
	}

	backupOut := runWard(t, binary, configDir, "backup", source)
	if !strings.Contains(backupOut, "snapshot ") {
		t.Fatalf("backup output = %q, want a snapshot id", backupOut)
	}

	restoreDir := t.TempDir()
	runWard(t, binary, configDir, "restore", "--out", restoreDir)

	got, err := os.ReadFile(filepath.Join(restoreDir, "precious.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

// TestUnauthenticatedBackupFails proves the credential is actually required.
func TestUnauthenticatedBackupFails(t *testing.T) {
	binary := buildWard(t)
	configDir := t.TempDir() // no signup, so no credential

	source := filepath.Join(t.TempDir(), "precious.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	cmd := exec.Command(binary, "backup", source)
	cmd.Env = append(os.Environ(),
		"WARD_CONFIG_DIR="+configDir,
		"WARD_SERVER="+serverURL,
		"WARD_API_KEY=",
	)
	if err := cmd.Run(); err == nil {
		t.Fatal("backup succeeded without a credential")
	}
}
```

- [ ] **Step 5: Run the end-to-end suite**

```bash
make e2e
```

Expected: `PASS` for both tests. This is the moment P1 is done.

- [ ] **Step 6: Update the README**

Replace `README.md` with the following. The outer fence here is four backticks so the inner three-backtick blocks survive the copy — the file itself uses ordinary three-backtick fences.

````markdown
# ward

Super Simple Backups for the Agentic Era.

**Status: P1 (walking skeleton).** Signup, single-file backup, and restore work
end to end against a local stack. See [the alpha roadmap](docs/specs/2026-07-21-ward-alpha-roadmap.md)
for what is deliberately missing and what comes next.

## Local development

```bash
make up      # postgres + seaweedfs + ward-server
make test    # unit and integration tests
make e2e     # the full signup -> backup -> restore round trip
make down    # tear down, including volumes
```

## Try it

```bash
export WARD_SERVER=http://localhost:8080
go run ./cmd/ward signup --email you@example.com
go run ./cmd/ward backup ./some-file.txt
go run ./cmd/ward restore --out ./restored
```

## Object storage compatibility

ward works against any S3-compatible store. Local development uses SeaweedFS,
pinned; the hosted service runs on Backblaze B2. **MinIO is not supported** —
its community repository was archived read-only in April 2026.

Two things matter if you are bringing your own store:

`WARD_S3_CHECKSUMS` defaults to `when_required`. Since v1.74.1 the AWS SDK
attaches a CRC32 to every upload and validates one on every download, which
some S3-compatible stores reject or mishandle. ward turns that off by default
and verifies every object with its own SHA-256 instead — at finalize on the
server, and again at restore on the client. If your backend handles the SDK
checksums correctly and you want them as well, set `when_supported`.

**Immutability is app-layer only at this stage.** ward records the object
version id of every snapshot and restores by it, which is the groundwork for
S3 Object Lock, but no storage-layer immutability is enforced yet and no
backend has been verified for it. Do not read the current behavior as a
durability guarantee against a compromised server.
````

- [ ] **Step 7: Commit**

```bash
git add Dockerfile Makefile docker-compose.yml test/e2e README.md
git commit -m "test: end-to-end signup, backup, and restore round trip"
```

---

## Definition of done

- [ ] `make test` passes with the compose stack up.
- [ ] `make e2e` passes both tests.
- [ ] `go vet ./...` is clean.
- [ ] A file backed up, then restored into a fresh directory, is byte-identical.
- [ ] `ward backup` without a credential fails rather than silently doing nothing.
