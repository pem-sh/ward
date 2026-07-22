SELECT id, email, plan, storage_cap_bytes, created_at
FROM accounts
WHERE id = @id;
