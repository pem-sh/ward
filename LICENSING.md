# Licensing

`ward` is a monorepo that ships two things under **two different licenses**.
The split follows the code, not the marketing: the client is permissively
open source, and the server is source-available with a no-competing-service
restriction.

## TL;DR

- **You may** read, self-host, modify, and redistribute all of ward.
- **You may not** use the **server** to offer a hosted/managed backup service
  that competes with ward's own hosted service — until the server's Functional
  Source License converts to Apache 2.0 (two years after each version's
  release).
- The **client** is plain Apache 2.0 — do whatever you want with it.

## The two licenses

### Server — [FSL-1.1-Apache-2.0](./LICENSE) (Functional Source License)

SPDX identifier: `FSL-1.1-ALv2` (this is SPDX's registered short name for the
"FSL v1.1, Apache 2.0 future license" template published at
<https://fsl.software>).

Source-available. You can use, copy, modify, and redistribute the server for
any **Permitted Purpose** — internal use, self-hosting, education, research.
The one thing you cannot do is a **Competing Use**: making the server available
to others as a commercial product or service that substitutes for ward or the
hosted ward service. Two years after each version is released, that version
automatically relicenses to Apache 2.0.

Applies to the server and its supporting packages:

| Path | Role |
|---|---|
| `cmd/ward-server/` | Server entry point |
| `internal/server/` | HTTP API, auth, signup, snapshots handlers |
| `internal/store/` | Postgres persistence (incl. `migrations/`, `queries/`) |
| `internal/blob/` | Object-storage (S3) layer |
| `internal/credential/` | Server-side credential issuance/verification |

### Client — [Apache-2.0](./LICENSE-Apache-2.0)

SPDX identifier: `Apache-2.0`.

The CLI and everything it links is fully open source under the Apache License
2.0 — no field-of-use restriction — so it can be installed, packaged (Homebrew,
distros), built against, and forked freely.

Applies to the client and its supporting packages:

| Path | Role |
|---|---|
| `cmd/ward/` | CLI entry point |
| `internal/cli/` | Cobra commands (signup, backup, restore) |
| `internal/client/` | HTTP client to the ward server |
| `internal/clientconfig/` | Client configuration |
| `internal/backup/` | Backup orchestration |
| `internal/restore/` | Restore orchestration |
| `internal/archive/` | Archive format |

There is no shared/overlap package: the server binary and the client binary
import completely disjoint sets of `internal/` packages, so every file falls
cleanly under exactly one license.

## Per-file source of truth

Every Go source file carries an `SPDX-License-Identifier` header. If a file is
ever copied out of this repo, that header — not this document — is the
authoritative statement of its license. The table above is a convenience map;
the headers govern.

## Why this split

ward is open core (see `DESIGN.md`): client and server are open and anyone can
self-host. The hosted service is how the project sustains itself, so the server
is licensed to prevent a third party from reselling it as a competing hosted
service, while still becoming fully open source on a two-year delay. The client
carries no such concern, so it stays maximally permissive.
