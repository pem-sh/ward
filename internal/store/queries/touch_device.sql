-- SPDX-License-Identifier: FSL-1.1-ALv2

UPDATE devices
SET last_seen_at = now()
WHERE id = @id;
