-- SPDX-License-Identifier: FSL-1.1-ALv2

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
