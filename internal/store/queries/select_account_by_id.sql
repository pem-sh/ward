-- SPDX-License-Identifier: FSL-1.1-ALv2

SELECT id, email, plan, storage_cap_bytes, created_at
FROM accounts
WHERE id = @id;
