INSERT INTO auth.accounts (email) VALUES ($1)
RETURNING id, email, role, status, created_at, updated_at, deleted_at, anonymized_at, auth_version;
