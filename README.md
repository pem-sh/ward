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

## License

ward is dual-licensed — see [LICENSING.md](LICENSING.md) for the reasoning and
[REUSE.toml](REUSE.toml) for the authoritative path-to-license map.

- **Client** (`cmd/ward` and its packages):
  [Apache 2.0](LICENSES/Apache-2.0.txt) — fully open source, do anything you
  like.
- **Server** (`cmd/ward-server` and its packages):
  [Functional Source License 1.1](LICENSE) (FSL-1.1-Apache-2.0). Self-host it,
  modify it, redistribute it — the only thing you can't do is run it as a
  hosted service that competes with ward's own. Each version converts to
  Apache 2.0 two years after release.
