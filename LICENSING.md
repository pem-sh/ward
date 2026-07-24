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

### Server — [FSL-1.1-Apache-2.0](./LICENSES/FSL-1.1-ALv2.txt) (Functional Source License)

SPDX identifier: `FSL-1.1-ALv2` (this is SPDX's registered short name for the
"FSL v1.1, Apache 2.0 future license" template published at
<https://fsl.software>).

Source-available. You can use, copy, modify, and redistribute the server for
any **Permitted Purpose** — internal use, self-hosting, education, research.
The one thing you cannot do is a **Competing Use**: making the server available
to others as a commercial product or service that substitutes for ward or the
hosted ward service. Two years after each version is released, that version
automatically relicenses to Apache 2.0.

Applies to the server binary, the packages only it imports (`internal/server`,
`internal/store` including `migrations/` and `queries/`, `internal/blob`,
`internal/credential`, `internal/app`, `internal/config`, `internal/logging`),
and the deployment files that exist to run it.

### Client — [Apache-2.0](./LICENSES/Apache-2.0.txt)

SPDX identifier: `Apache-2.0`.

The CLI and everything it links is fully open source under the Apache License
2.0 — no field-of-use restriction — so it can be installed, packaged (Homebrew,
distros), built against, and forked freely.

Applies to the CLI binary and the packages only it imports (`internal/cli`,
`internal/client`, `internal/clientconfig`, `internal/backup`,
`internal/restore`, `internal/archive`), plus the end-to-end suite in
`test/e2e`, which drives the CLI and imports no server package.

There is no shared/overlap package: the server binary and the client binary
import completely disjoint sets of `internal/` packages, so every file falls
cleanly under exactly one license.

Repository infrastructure that ships in neither binary — documentation, the
Makefile, CI configuration, the license check itself — is Apache-2.0.

## Where the split is actually written down

[`REUSE.toml`](./REUSE.toml) at the repo root is the authoritative map from
path to license, following the [REUSE specification](https://reuse.software).
The prose above describes the split; `REUSE.toml` defines it. If the two ever
disagree, `REUSE.toml` is right and this document needs fixing.

Every `.go` and `.sql` file additionally carries its own
`SPDX-License-Identifier` header, so that a file copied out of this repo still
states its own terms. Files that cannot carry a comment —
`deploy/seaweedfs-s3.json` — are covered by `REUSE.toml` alone, which is why a
header-only policy was not enough on its own.

Both halves are checked on every pull request, so this cannot silently rot:

- `reuse lint` (the `REUSE compliance` step in CI) fails if any file lacks
  copyright or license information.
- `test/license` fails if a tracked file matches no glob in `REUSE.toml`, if it
  matches more than one, or if a `.go`/`.sql` header disagrees with the glob it
  falls under. It runs under plain `go test ./...` — no extra tooling.

Adding a new top-level directory means adding it to a glob in `REUSE.toml`.
CI will tell you if you forget.

The full license texts live in `LICENSES/`, where the REUSE spec requires them.
The root `LICENSE` is a copy of `LICENSES/FSL-1.1-ALv2.txt`; it stays because
GitHub only reads a root `LICENSE` when it labels the repository. The
duplication is deliberate, and `test/license` fails if the two ever drift
apart.

## Why this split

ward is open core (see `DESIGN.md`): client and server are open and anyone can
self-host. The hosted service is how the project sustains itself, so the server
is licensed to prevent a third party from reselling it as a competing hosted
service, while still becoming fully open source on a two-year delay. The client
carries no such concern, so it stays maximally permissive.
