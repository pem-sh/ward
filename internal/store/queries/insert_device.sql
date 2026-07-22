INSERT INTO devices (id, account_id, name, token_id, credential_hash, provisioned_via)
VALUES (@id, @account_id, @name, @token_id, @credential_hash, @provisioned_via)
RETURNING id, account_id, name, token_id, credential_hash, provisioned_via, created_at;
