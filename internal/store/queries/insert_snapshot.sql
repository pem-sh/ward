-- SPDX-License-Identifier: FSL-1.1-ALv2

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
