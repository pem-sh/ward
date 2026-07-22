INSERT INTO accounts (id, email)
VALUES (@id, @email)
RETURNING id, email, plan, storage_cap_bytes, created_at;
