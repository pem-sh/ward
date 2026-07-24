-- SPDX-License-Identifier: FSL-1.1-ALv2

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
