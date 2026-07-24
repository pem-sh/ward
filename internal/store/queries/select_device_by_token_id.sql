-- SPDX-License-Identifier: FSL-1.1-ALv2

SELECT id, account_id, name, token_id, credential_hash, provisioned_via, created_at
FROM devices
WHERE token_id = @token_id;
