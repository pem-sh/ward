# ward — Alpha Roadmap

**Status:** approved 2026-07-21
**Source design:** [DESIGN.md](../../DESIGN.md)

## 1. What alpha means

Alpha is **"it works for me."** Not a beta, not a launch. The bar is that Ethan can run
`ward signup`, `ward watch` a real file on a real machine, walk away, and get that file back
weeks later — against a locally hosted stack.

Everything in DESIGN.md §2 that does not serve that sentence is beta. That includes several
things DESIGN.md files under "must have": the `ward login` device flow, the web UI, S3 Object
Lock, and the shipped `SKILL.md`. They are must-haves for a product people pay for. They are not
must-haves for proving the thing works. §4 of this document is the full ledger.

## 2. Approach: walking skeleton, not layers

The obvious decomposition is horizontal — build the server, then server auth, then the client,
then client auth, then the backup logic, then restore. It was the starting sketch and it was
rejected for one reason: it defers the riskiest seam in the system to the end.

That seam is client → server → object store: presigned URLs, multipart uploads, checksum
verification at finalize, and the round trip back out. Everything before it can be tested against
mocks and appear healthy. If the seam is wrong, it is wrong in phase 6 of 8, after five phases of
code have been shaped around the assumption that it works.

So P1 delivers a vertical slice instead: ugly, featureless, and real end to end. `ward signup` →
credential issued → `ward backup ./foo.txt` → bytes in object storage → `ward restore` → bytes back, with
an E2E test that proves it. Every later phase thickens one concern against that same test suite.

Two consequences worth stating plainly:

**P1 is larger than a layer-first phase 1.** It spans both binaries, Postgres, and object storage.
That is the cost of buying down integration risk early, and it is accepted.

**P1 code gets revised later.** P1 tars the whole target and uploads it every time. P2 bolts change
detection onto that. P3 teaches it that SQLite files need different handling. This is intended —
the skeleton exists to be correct about *shape*, not about behavior.

The one thing that is **not** stubbed is authentication. Skeletons that fake auth are miserable to
retrofit, and real credential issuance is a few hundred lines rather than a phase. P1 issues a
genuine 256-bit credential, stores an argon2id hash, and verifies a bearer token on every request.
What gets deferred is device flow, rotation, and revocation — not authentication itself.

## 3. Phases

Each phase's exit criterion is a passing end-to-end case, not "the code is written."

### P1 — Walking skeleton

Monorepo layout (`cmd/ward`, `cmd/ward-server`, `internal/`), a docker-compose stack of
ward-server + Postgres + SeaweedFS, and a migration tool.

Server: `POST /v1/signup` creates account, device, and a 256-bit machine credential — returned once
in the response, stored only as an argon2id hash. Bearer middleware on everything else. Upload is
begin → presigned PUT → finalize-with-checksum, where the server independently verifies size and
checksum against the object before committing the row, and records the `object_version_id` the store
returns. Download is a presigned GET **resolved by version id**, not by key — cheap now, and the
prerequisite for Object Lock in P5 (see the immutability gap in §4).

Client: `ward signup --email`, credential written to `~/.config/ward/credentials` at 0600 with
`WARD_API_KEY` taking precedence, `ward backup <file>` (single file, whole-archive, every time),
`ward restore`.

**Exit:** an E2E test boots the compose stack, runs signup → backup → restore, and byte-diffs the
round trip.

### P2 — Targets and change detection

The `targets` table, with devices owning targets — the same path on two machines is two targets.
`ward watch <path> [--keep N]` and `ward unwatch`. Local client state in `~/.local/state/ward/state.db`
holding a manifest of `(rel path, size, mtime, sha256)` per target — which makes `modernc.org/sqlite`
the first client dependency that matters, chosen because it is CGO-free and therefore cross-compiles
to macOS, Linux, and Windows without a toolchain per target. Directory walking into `.tar.zst`.
Upload is skipped entirely when the manifest is unchanged. `ward status`, `ward list`,
`ward backup --all`, and restore addressed by target plus snapshot. The soft size guardrail (warn
above a configurable threshold, default 5 GB) lands here.

Two constraints on how this is built, both of which are painful to retrofit:

**Hashing is SHA-256, from the standard library.** The hash is not a performance hint — it is the
sole decision of whether a changed file gets backed up at all, so a collision is silent data loss.
Targets are small by design, which makes a non-collision-resistant hash a bad trade. It is also
already the archive checksum, so this is one hash function in the codebase rather than two.
(DESIGN.md §6 originally specified xxHash64; it was corrected to match.)

**Change detection lives behind the handler interface, not in front of it.** The obvious structure —
hash the source, compare, then dispatch to a handler — is wrong, and P3 explains why. Building it
that way means tearing it apart one phase later, so P2 defines the handler seam even though the only
handler is a passthrough that hashes files on disk.

**Exit:** watch a directory, back up twice with no changes, assert the second run uploads nothing;
touch one file, assert the third run uploads.

### P3 — SQLite handler

Detection by header magic rather than file extension. Snapshot via SQLite's **online backup API**
(`modernc.org/sqlite` exposes it as `NewBackup`, added in v1.24.0), archive the result, delete the
temp. Retry with backoff when an exclusive writer holds the file, surfacing a warning through
`ward status` when it ultimately fails. Handler dispatch sits behind the interface P2 established, so
a Postgres dump handler slots in later without touching the backup loop.

**Not `VACUUM INTO`.** Both are online-safe, but VACUUM rebuilds the database, and SQLite documents
that it "may change the ROWIDs of entries in any tables that do not have an explicit INTEGER PRIMARY
KEY." A restore whose rows have been renumbered is not a faithful restore — any external reference to
those rowids breaks. For a backup product that is disqualifying, whatever the space savings. The
backup API copies pages and preserves the file as it is. (DESIGN.md §6 originally specified
`VACUUM INTO`; it was corrected to match.)

**The WAL ordering bug this phase has to fix.** In WAL mode, committed transactions can live entirely
in `app.db-wal` while `app.db` itself is untouched. So hashing the watched path and skipping on "no
change" silently skips real, committed data — indefinitely, for a database that is being written to
constantly, which is exactly the case ward exists for. The order must be inverted for SQLite targets:

1. Take the consistent snapshot first.
2. Hash the finished snapshot.
3. Compare that hash to the last uploaded snapshot's hash.
4. Skip the upload only if they match.

The snapshot is taken every run and discarded when unchanged. That is more work per run than hashing
a file, and it is not optional — it is the only ordering that is correct for a WAL database. This is
why P2 must put change detection behind the handler interface: the generic handler compares source
hashes, the SQLite handler compares snapshot hashes, and no single pre-dispatch step can do both.

**Exit:** hammer a live WAL-mode SQLite database with concurrent writes for the duration of a backup;
the restored copy passes `PRAGMA integrity_check`. Then commit a transaction that lands only in the
WAL, run a backup, and assert it is **not** skipped.

### P4 — Scheduling

`ward watch` writes a launchd LaunchAgent at `~/Library/LaunchAgents/com.ward.backup.plist` running
`ward backup --all --quiet`, and idempotently re-verifies and repairs that entry on every
invocation. One scheduler entry total, default 24h. `ward doctor [--fix]` checks the scheduler
entry, server connectivity, and credential validity.

All macOS-specific code is confined to a single scheduler package behind an interface, so Linux and
Windows are an implementation of that interface in beta rather than an excavation.

**Exit:** a scheduled run fires and produces a snapshot with no human in the loop; `ward doctor`
detects a deliberately corrupted plist and `--fix` repairs it.

### P5 — Retention and immutability (app layer)

`immutable_until` is set at creation to `created_at + 30 days` — a **server-side constant**, not
derived from the target's `keep_n`. Deriving it from client-supplied retention would put a permanent,
billable commitment behind an API key; a constant removes that rather than bounding it. No API path
mutates or deletes a snapshot before that timestamp, and machine credentials structurally cannot
delete anything at any time. A Postgres-backed background job (river) prunes snapshots past keep-N
once their immutability has lapsed. `DELETE /v1/targets/{id}` unwatches a target without touching
its snapshots, which continue to age out under retention.

The consequence to build for: **keep-N is what the system converges to, not a cap during the
immutability window.** A target with `keep_n=3` and daily backups holds ~30 snapshots for the first
30 days. Pruning must be written expecting that, and P6's usage accounting has to decide whether
those extra snapshots count against a user's storage cap — being pushed over a cap by ward's own
safety margin is not a defensible bill.

river is pgx-native and requires pgx rather than `database/sql`, which is a second reason P1's store
is built on pgxpool: the first background job would otherwise force the migration anyway.

Storage-layer immutability stays in beta, but P5 is where the **conformance suite** would land if it
were pulled forward, and there is a case for doing so: it is the gate on whether SeaweedFS — alpha's
own local store — may be labeled anything more than app-layer. Left in beta here because alpha makes
no storage-layer claim, so there is nothing yet to be wrong about.

**Exit:** a delete attempt with a valid machine credential returns 403; a snapshot still inside its
immutability window is not pruned even when it is past keep-N; once the window lapses, pruning leaves
exactly N and the oldest survivor is newer than every pruned one.

### P6 — Billing (Stripe test mode)

Plans and `storage_cap_bytes` on the account, a `usage_daily` rollup job, and the unbilled-signup
grace window (7 days, 1 GB soft cap). Signup returns a Stripe payment link, both human-readable and
in `--json`. `ward billing status|setup` and `ward upgrade`. Stripe webhooks sync plan changes back
into the account. Quota enforcement refuses new snapshots at cap with a structured error while
leaving existing backups untouched.

**Exit:** an account crosses its cap and the next backup fails with a structured, actionable error;
a test-mode payment link attaches billing and lifts the cap.

### P7 — Agent surface and dogfood

`--json` is added per command as those commands are built in P1–P6; P7 is where those schemas get
stabilized and versioned rather than invented. Adds the structured error envelope
(`{"error": {"code", "hint", "retryable"}}`), exit codes (0 ok, 1 partial, 2 config, 3 auth,
4 quota), `ward devices list|revoke`, and resumable multipart upload with backoff.

Then the actual point of alpha: run ward against real targets on a real machine for a couple of
weeks and fix what breaks. Failures found here outrank the remaining feature list.

**Exit:** two weeks of unattended scheduled backups on a real machine, followed by a successful
restore of a target backed up on day one.

## 4. Deliberately deferred to beta

This section is the point of the document. These are known gaps, chosen rather than overlooked.

**Auth.** No `ward login` device flow. No credential rotation. No OS keychain — credentials live in
a 0600 file only. No email is actually sent; the confirmation and recovery email is logged to
stdout. Consequence: an account's email is unverified, and a lost credential means a dead account.

**Immutability.** Application layer only. No S3 Object Lock, which means the design's central
promise is half-delivered in alpha: a stolen credential cannot destroy backups, but a compromised
*server* still can. This is the most significant gap in the list and the first to close in beta.

The backend question behind it is now **resolved**: Backblaze B2 for the hosted service. R2's Bucket
Locks are per-prefix rules in Cloudflare's own control plane rather than S3 `PutObjectRetention`,
with no compliance mode, so they cannot express per-snapshot retention. See DESIGN.md §7.

What alpha does carry forward is the **plumbing**, so beta is a configuration change rather than a
schema migration and a rewritten restore path: `object_version_id` is stored at finalize from P1
onward, and restores resolve by version id rather than by key (§P1). Object Lock protects a specific
object *version*, and a PUT over a locked key legitimately creates a new one — so a restore that
resolved by key alone would hand back an attacker's overwrite while the genuine locked snapshot sat
intact underneath. Retrofitting that later would mean a migration plus reworking the one code path
whose correctness matters most.

**Platforms.** macOS only. Linux and Windows are unbuilt and untested, though P4 keeps the
platform-specific surface to one package.

**Storage.** Every snapshot is a complete archive. No incremental, no chunking, no dedup, no
content-addressing — consistent with DESIGN.md §2's non-goals, and restated here because it is the
thing most likely to be mistaken for an oversight.

**S3 compatibility.** Alpha runs against one local store — SeaweedFS, pinned. **Not MinIO:** its
community repository was archived read-only on 2026-04-25 and is marked no longer maintained, and a
durability product cannot ship an unmaintained storage engine in its default Compose file.

Alpha ships a `WARD_S3_CHECKSUMS` knob defaulting to `when_required`, because since v1.74.1 the AWS
SDK attaches a CRC32 to every upload and validates one on every download — behavior some
S3-compatible stores reject or mishandle. The compatible setting is the default and the stricter one
is opt-in; ward's own SHA-256 verification is unaffected either way.

Testing against B2 and other backends is beta work, and the mechanism for it is the next entry.

**Conformance suite.** No `ward conformance` command (DESIGN.md §2.15, §9). This is the artifact that
decides which backends may claim storage-layer immutability, so it belongs with the Object Lock work
in beta, not before it — there is nothing to conform to while alpha is app-layer only. It matters
here for one reason: **SeaweedFS is alpha's local store and has an unresolved enforcement record.**
It accepted `PutObjectRetention` while storing it as inert metadata and allowing immediate deletion
(#7194), and a later release still permitted pre-retention deletes against a compliance-locked object
(#8350). For alpha this is harmless, because alpha claims app-layer immutability only. It becomes
disqualifying the moment ward claims otherwise, and the suite — not the vendor's documentation — is
what settles it.

**Encryption.** TLS in transit and SSE at rest. No E2E encryption. The `snapshots.encryption` column
exists from P1 so that adding `e2e-age` later is additive rather than a migration.

**Stripe Projects.** No `/v1/provision/*` endpoints. Instead, provisioning lives behind an internal
service boundary — `ProvisionAccount`, `IssueCredential`, `SetTier` — of which the signup handler is
merely one caller. The Agentic Provisioning Protocol endpoint becomes an adapter over that boundary
in beta rather than a rewrite of it. This is the one place where alpha spends design effort on a
beta concern, and it is worth it because retrofitting a provisioning seam is expensive.

**Web.** No UI of any kind.

**Agent-facing docs.** No shipped `SKILL.md`, no docs site, no `llms.txt`. P7 delivers the
machine-readable *interface* — stable `--json` schemas, error codes, exit codes — which is what a
skill would document. Writing the skill before that interface settles would mean writing it twice.

**Notifications.** No stale-backup email alerts, no webhooks. A silently broken backup is visible
only through `ward status` in alpha.

**Ops.** Local compose only. No deployment, no staging environment, no multi-tenant tooling. The
hosted service does not exist yet.

## 5. Testing

One E2E suite, grown across phases. Each phase adds cases to it; no phase gets a throwaway harness.
It runs against the compose stack, so the question "does the presigned-URL flow actually work" is
answered continuously rather than once.

Beneath it, the logic that matters lives in tested pure functions rather than in HTTP handlers or
CLI commands: manifest diffing and change detection, retention selection, handler dispatch, quota
and grace-window arithmetic, credential hashing and verification. Server handlers and CLI commands
stay thin — parse, call, format.

## 6. Sequencing notes

P1 must come first because everything tests against it. P6 must come after P5, because quota
enforcement needs retention to define what storage a plan is actually holding.

P4 and P5 are genuinely independent and could run in parallel: P4 is entirely client-side (launchd,
`doctor`), P5 entirely server-side (immutability rules, pruning). Both need P2's `targets` table
first.

**P2 and P3 are not parallelizable**, despite looking like it. P3's WAL ordering requirement dictates
the shape of P2's change detection — the handler interface has to exist before change detection is
written, or change detection gets built in the wrong place and rewritten. Build P2 first, and build
its handler seam with P3's requirement already in view.

Auth beyond P1's machine credential — email verification, device flow, account recovery, a human
web session — was considered as a phase before P6 and deferred. Billing in alpha attaches to a
single known account, so an unverified email is a survivable gap. It stops being survivable the
moment a second person signs up, which makes it a beta blocker.
