# Super Simple Backup (ward)

**Design Document — v0.3 (Agent-First, Live Day 1)**

## 1. Vision

Back up the files you actually care about — scattered config files, SQLite databases, key documents — with a one-time, sub-60-second setup, and never think about it again. And critically: **that setup should be executable end-to-end by an AI agent with zero human UI interaction.**

The canonical path — agent-led, against the hosted service, **live day 1 with zero external dependencies**:
```
brew install ward
ward signup --email you@example.com   # headless: account + credential created, billing link returned
ward watch ~/data/app.db              # done, backed up daily forever
```

Goal state (fast follow, once ward is accepted as a Stripe Projects provider):
```
stripe projects add ward/vault        # account + credential + billing via Shared Payment Token, all in one
```

Human fallback: `ward login` (browser device flow) and a read-mostly web UI. The web is the fallback, never the front door.

**Philosophy:**
- **Agent-first, human-second.** This is not a SaaS of old. Agents provision infrastructure now; every account-lifecycle operation (signup, credential issuance, billing, upgrades, restore) must be fully executable from the CLI/API with structured output. The web UI is a secondary, read-mostly convenience for humans.
- **Not a computer backup.** Backblaze backs up your machine. Dropbox syncs a folder. ward protects a handful of precious files wherever they live — laptops, servers, agents' own working state.
- **Set and forget.** Long-lived credentials, OS-native scheduling, immutable storage. Zero maintenance after setup.
- **Open core.** Client and server are open source (single GitHub repo). Anyone can self-host. The hosted service exists for people — and agents — who'd rather pay a few dollars than run infrastructure.

## 2. MVP Requirements

### Must have
1. **Headless account provisioning via ward's own CLI — the day-1 canonical path.** `ward signup` creates the account, issues the machine credential, and returns a billing setup link, entirely from the terminal against the hosted service. No browser required to be backing up; no dependency on any third-party catalog or approval process.
2. **Stripe Projects readiness.** The provisioning API is designed to Agentic Provisioning Protocol shape from day 1 (account create/link, credential sync, tier change, owner/actor model), so catalog listing is a registration exercise, not a rebuild. Catalog acceptance itself is a fast-follow goal, not an MVP gate.
3. `ward login` — browser device-code flow as the human fallback, issuing the same long-lived machine credential.
4. `ward watch <path>` — register a file or folder as a backup target; self-registers with the native OS scheduler.
5. Automatic periodic backup (default: every 24h). Skips upload when nothing changed.
6. SQLite-aware backup: live `.db` files are snapshotted safely, never raw-copied.
7. Immutable snapshots: within the retention window, nothing can modify or delete a stored snapshot — not the user, not a stolen API key, not the operator.
8. Retention: keep last **N** snapshots per target (default N=30, configurable per target).
9. `ward restore` — CLI download of any snapshot as an archive.
10. `ward status` — all targets, last backup time, last result, storage used. Human-readable and `--json`.
11. **Every command supports `--json`** with stable schemas and meaningful exit codes. Agents are first-class operators of this tool day-to-day, not just at setup.
12. **`ward` agent skill** shipped in the repo (SKILL.md): structured instructions so any coding agent can install, configure, verify, and troubleshoot ward autonomously.
13. Billing on the hosted service: paid-only, two tiers (see §9), managed via Stripe — upgradable from the CLI (`ward upgrade` / `stripe projects upgrade`).
14. Cross-platform client: macOS first, then Linux, then Windows. Single static binary.

### Explicit non-goals (MVP)
- No continuous/real-time backup, no filesystem watching — scheduled runs only.
- No incremental/chunked/deduplicated storage — each snapshot is a complete archive. (Targets are small by design; correctness beats cleverness.)
- No web-based restore or file browser. Web UI is read-mostly: device-link confirmation, revocation, usage view.
- No E2E encryption by default (see §8 — optional, door architected open).
- No GUI, no menubar app.
- No whole-disk backup; soft guardrails against it (warn above a configurable target size, e.g. 5 GB).

## 3. Competitive positioning

| Tool | Hosted? | Agent-provisionable? | Scope | Gap ward fills |
|---|---|---|---|---|
| restic / Kopia | No (BYO bucket) | No | Files/dirs | Great engines, but you're the sysadmin; no account-and-done, no headless signup. |
| Tarsnap | Yes | No | Files/dirs | Closest philosophically; closed source, hostile UX, human-oriented signup. |
| Backblaze | Yes | No | Whole computer | Wrong scope; can't run on servers naturally. |
| Dropbox / Drive | Yes | No | One synced folder | Sync ≠ backup; no immutability. |
| Litestream | No | No | SQLite only | SQLite replication only; ward generalizes. |

**Nothing in the backup space is a Stripe Projects provider or agent-provisionable today.** The wedge is now sharper: restic-grade client + Tarsnap-style hosted service + open source + the *only* backup service an agent can fully set up, pay for, and operate without a human clicking anything.

The timing argument: 70% of Stripe CLI API requests already come from agents, and agents building apps need durable backup for the state they create (SQLite files especially — the default datastore of agent-built apps). ward is the backup primitive for that world.

## 4. Account Provisioning & Auth (agent-first)

Three paths to a credential, in priority order:

### Path A — Direct headless CLI signup (canonical, live day 1)
`ward signup --email you@example.com [--server https://backup.example.com]`:
1. Server creates the account and a **vault**, issues the machine credential immediately — the device is backing up within seconds, before any human touches anything.
2. Response includes a Stripe payment link for billing setup; the CLI prints it (and `--json` returns it structured so an agent can surface it to its human). One click by a human, once, ever. Until billing is attached: 7-day grace window, 1 GB soft cap — enough for the first backups to land, tight enough to prevent abuse.
3. A confirmation email doubles as account recovery bootstrap.
This path has **zero external dependencies** — no catalog approval, no partner timeline. It works identically against self-hosted instances (which will never be in Stripe's catalog), so it must be first-class forever, not a stopgap.

### Path B — Stripe Projects (the goal state for agents)
1. `stripe projects add ward/vault` → Stripe calls ward-server's Agentic Provisioning Protocol endpoint → account keyed to the Stripe account/org, vault provisioned, machine credential issued.
2. Credentials (`WARD_API_KEY`, `WARD_VAULT_ID`) sync back into the project environment, agent-readable.
3. Billing resolves in the same flow via Shared Payment Token — the one human click in Path A disappears entirely.
4. Teammates on the same Stripe org join the same ward account (owner-vs-actor model), sharing billing.
Because Path A's API is built to APP shape, this is catalog registration + conformance, not new engineering. Pursue acceptance in parallel with launch; it upgrades the canonical path but never gates it.

### Path C — Browser flows (human fallback)
`ward login` device-code flow (like `gh auth login`), plus web signup. Fallback, never the front door.

### Credential model (all paths converge here)
- **Machine credential**: random 256-bit key, shown/synced once, stored hashed (argon2id) server-side. Effectively non-expiring (10-year validity, client silently rotates well before expiry). Stored in OS keychain where available, else `~/.config/ward/credentials` (0600). `WARD_API_KEY` env var takes precedence — agents and CI just work.
- Scoped to one device. Can create snapshots and read its own device's data; can **never** delete anything.
- Revocable per device (CLI: `ward devices revoke`; also web UI). Revocation ≠ deletion — snapshots persist.

## 5. CLI Design

Binary name: `ward`. Homebrew (macOS), curl script / apt / AUR (Linux), Scoop/winget (Windows).

```
ward signup --email <e>          # headless account creation (Path A, canonical)
ward login                       # browser device flow (Path C, fallback)
ward watch <path> [--keep N]     # add target; idempotently registers scheduler
ward unwatch <path>
ward backup [<path>] [--all]     # run now
ward status [--json]             # targets, last/next run, sizes, account usage
ward list <path> [--json]        # snapshots for a target
ward restore <path> [--snapshot <id>] [--out <dir>]
ward devices [list|revoke]
ward billing [status|setup]      # current plan/usage; upgrade instructions or SPT flow
ward upgrade [--tier grow]       # move to pay-as-you-grow (via Stripe)
ward doctor [--fix]              # verify scheduler, connectivity, key validity
```

Agent-facing design rules:
- **`--json` everywhere**, stable versioned schemas. Errors are structured too: `{"error": {"code": "TARGET_LOCKED", "hint": "...", "retryable": true}}`.
- Meaningful exit codes (0 ok, 1 partial, 2 config error, 3 auth error, 4 quota/billing).
- Every command non-interactive with flags; interactive prompts only when TTY detected and flags absent.
- `ward doctor --fix --json` is the agent's self-healing loop.
- Repo ships `SKILL.md` (installable via the skills ecosystem) covering: install per-OS, provision via Projects or signup, watch/verify/restore flows, troubleshooting decision tree. Docs site serves `llms.txt` and every docs page as clean markdown.

### Scheduling — no daemon
The client is never resident. `ward watch` registers the binary with the native scheduler:

| OS | Mechanism | Notes |
|---|---|---|
| macOS | launchd LaunchAgent (`~/Library/LaunchAgents/com.ward.backup.plist`) | Runs missed jobs after wake. |
| Linux | systemd user timer, `Persistent=true`; cron fallback | Catches missed runs. |
| Windows | Task Scheduler via `schtasks` | Wake-tolerant. |

One scheduler entry total, running `ward backup --all --quiet` (default 24h, configurable). `ward watch` re-verifies/repairs the entry on every invocation.

## 6. Client Architecture

**Language: Go.** Single static binary, trivial cross-compilation; the genre (restic, rclone, Kopia) proves the fit. Target < 30 MB RSS during a typical backup. SQLite access via `modernc.org/sqlite` — CGO-free, so cross-compiling to macOS, Linux, and Windows needs no per-target toolchain.

### Backup run (per target)

**Change detection is per-handler, not a step in front of the handlers.** The two orderings below are not interchangeable, and no single pre-dispatch step is correct for both.

1. **Staging + change detection.**
   - **Regular files/folders** → walk target; manifest of `(rel path, size, mtime, sha256)`; compare to last-uploaded manifest. Identical → skip, log, exit. Otherwise stream to `.tar.zst`.
   - **SQLite files** (header magic, not extension): never raw-copy — a live copy can capture a torn, corrupt state. Snapshot via SQLite's **online backup API**, archive that, delete temp. Locked by exclusive writer → retry w/ backoff → surface warning in `status`.

     Order matters: snapshot **first**, then hash the finished snapshot, then compare against the last uploaded snapshot's hash, and skip only on a match. In WAL mode a committed transaction can live entirely in `app.db-wal` while `app.db` is untouched, so hashing the watched path first would silently skip real committed data — indefinitely, for a database under constant writes, which is the case ward exists for.

     Not `VACUUM INTO`: it rebuilds the database, and SQLite documents that VACUUM "may change the ROWIDs of entries in any tables that do not have an explicit INTEGER PRIMARY KEY." A restore with renumbered rows is not a faithful restore. The backup API copies pages and preserves the file as-is.
   - Handler slot generalizes later (Postgres dump, etc.).
2. **Upload.** `POST /v1/targets/{id}/snapshots` → pre-signed S3 URLs → resumable multipart → finalize with checksum; server independently re-reads the object and verifies before committing.
3. **Record.** Local state in `~/.local/state/ward/state.db` (SQLite, naturally).

**Hashing is SHA-256 throughout** — change detection and archive checksums both. The hash is not a performance hint here; it is the sole decision of whether changed data gets backed up at all, so a collision is silent data loss. Targets are small by design, which makes a non-collision-resistant hash a bad trade, and one hash function in the codebase beats two.

Failure handling: backoff within run; next scheduled run retries. Target unsuccessful for > 2× its interval → server flags it → email alert (the one notification that matters: "your backup is silently broken"). Post-MVP: webhook alerts so agents/monitoring can consume the same signal.

## 7. Server Architecture

**One Go monolith + Postgres + any S3-compatible object store.** Deliberately boring.

```
  ward CLI ───── HTTPS ──►┌──────────────────────────┐
  Stripe (APP + billing  │   ward-server (Go)        ├──► Postgres
   webhooks) ── HTTPS ──►│   - REST API /v1         │
  Browser ──── HTTPS ──► │   - provisioning endpoint├──► S3-compatible store
                         │   - minimal web UI       │      (Object Lock)
                         │   - background jobs      │
                         └──────────────────────────┘
```

- **API:** REST + JSON, versioned `/v1/`. Identical for hosted and self-hosted.
- **Provisioning endpoint:** implements Stripe's Agentic Provisioning Protocol — account create/link, credential issuance/rotation/revocation, tier changes, owner-vs-actor org mapping. (Hosted service registers in the Projects catalog; endpoint code is open source so the pattern is reusable.)
- **Web UI (read-mostly):** signup fallback, device-link confirmation, device revocation, usage/billing view. No restore, no file browser in MVP.
- **Background jobs:** in-process (Postgres-backed queue, e.g. river): retention pruning, usage rollups, stale-backup alerts, Stripe billing sync.
- **Storage:** `s3://{bucket}/{account_id}/{target_id}/{snapshot_id}.tar.zst`. Hosted on Cloudflare R2 or Backblaze B2 (cheap egress → cheap restores). Self-host: anything S3-compatible incl. MinIO.
- **Self-host deployment:** one Docker Compose file (`ward-server` + `postgres` + optional `minio`). If self-hosting takes > 10 minutes, we've failed.

### API surface (MVP)
```
POST /v1/provision/*              # Agentic Provisioning Protocol (Stripe Projects)
POST /v1/signup                   # headless direct signup
POST /v1/auth/device/start|poll   # browser device-code flow
GET  /v1/account                  # plan, usage, caps
POST /v1/targets                  # register target
GET  /v1/targets
POST /v1/targets/{id}/snapshots   # begin upload (pre-signed URLs)
POST /v1/snapshots/{id}/finalize  # commit with checksum
GET  /v1/targets/{id}/snapshots
GET  /v1/snapshots/{id}/download  # pre-signed GET
DELETE /v1/targets/{id}           # unwatch (snapshots honor retention)
POST /v1/billing/upgrade          # tier change (SPT via Stripe, or payment-link flow)
```

## 8. Data Model (Postgres)

```
accounts    (id, email, stripe_org_id?, plan, storage_cap_bytes, created_at)
devices     (id, account_id, name, credential_hash, provisioned_via, last_seen_at)
targets     (id, account_id, device_id, path, keep_n, interval_hours, created_at)
snapshots   (id, target_id, size_bytes, checksum, manifest_jsonb,
             object_key, encryption, immutable_until, created_at)
usage_daily (account_id, date, bytes_stored)
```

Devices own targets — the same path on two machines is two targets; a leaked laptop key can't touch server backups. `provisioned_via` (`stripe_projects | signup | device_flow`) keeps auth paths auditable.

## 9. Immutability, Retention, Security

**Immutability is the core promise**, enforced in two layers:
1. **Application:** no API exists to modify/delete a snapshot before `immutable_until` (creation + retention window, floor of 7 days). Machine credentials create and read — never delete.
2. **Storage:** S3 Object Lock (compliance mode) on the hosted bucket matching `immutable_until`. Even a fully compromised server can't destroy backups early. Self-hosters always get app-layer; Object Lock if their store supports it.

This matters double in an agent-first world: an agent with your `WARD_API_KEY` — or a prompt-injected one — structurally *cannot* destroy your backups. The credential's capabilities make the safe thing the only thing.

**Retention:** background job prunes past keep-N once immutability lapses. Per-target, default 30.

**Encryption:** TLS in transit; SSE at rest. **Optional E2E** (post-MVP, architected now): client-side age encryption with passphrase-derived key; `snapshots.encryption` field (`none | sse | e2e-age`) exists from day one so it's additive, not a migration.

## 10. Pricing (hosted service only)

No free tier — the free tier is self-hosting. Two paid tiers:

1. **Capped.** Flat, cheap, predictable: e.g. **$2/month or $20/year for 10 GB**, hard cap. At cap, new snapshots refused loudly (status, email, structured error agents can react to); existing backups never touched. Prepay a year and forget it.
2. **Pay-as-you-grow.** Capped plan + metered overage (e.g. **$0.10/GB-month** on peak usage). Explicit opt-in — no surprise bills.

Billing rails:
- **Day 1 (all paths):** Stripe payment links + customer portal. `ward signup` and `ward billing setup` return the link (human-readable and `--json`); one human click attaches payment, then never again. No checkout page ever built.
- **Goal state (via Stripe Projects):** tier selection at provision time or `stripe projects upgrade`; payment via Shared Payment Token — the one human click disappears.
- Usage metering from `usage_daily` (Stripe usage-based billing / Metronome as it matures).
- Unit economics: R2/B2 cost ~$0.005–0.015/GB-month; comfortable margins at these prices.

## 11. Open Core Split

Single repo, Apache-2.0, client + server. Everything needed to self-host is open: full API, provisioning-protocol implementation, scheduler integration, immutability enforcement, the agent skill.

Hosted-only (closed or config-gated): Stripe billing wiring, Projects catalog registration, multi-tenant ops tooling. The line: **features of the product are open; features of the business are not.**

## 12. Roadmap after MVP

1. **Stripe Projects catalog acceptance** — the #1 fast-follow. API already APP-shaped; this is registration, conformance, and partnership. Upgrades the agent path from "one human click for billing" to zero clicks.
2. Linux + Windows client parity (macOS ships first).
3. Webhook/event stream for backup health (agent- and monitoring-consumable).
4. E2E encryption (age-based).
5. MCP server exposing status/restore, for conversational agents distinct from CLI-native coding agents.
6. Web restore (browse snapshots, download from dashboard).
7. Incremental/content-addressed storage for larger targets.
8. More handlers: Postgres/MySQL dumps, exclude globs.
9. Team accounts beyond the Stripe-org mapping.

## 13. Open Questions

- Stripe Projects catalog: application/partnership process and timeline — is developer-preview partnership open, and what does APP conformance testing look like? (Action: start this conversation before launch; backup is an unoccupied category in the catalog.)
- Naming: `ward` binary collides with Secure Scuttlebutt's CLI; provider slug `ward/vault` vs alternates.
- Default interval 24h — right default?
- Immutability floor (7 days) — long enough for the ransomware/rogue-agent story?
- Unbilled-signup abuse limits for Path A (7-day grace, 1 GB cap assumed).
