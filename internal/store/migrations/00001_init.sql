-- SPDX-License-Identifier: FSL-1.1-ALv2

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
