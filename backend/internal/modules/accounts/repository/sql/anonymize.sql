UPDATE auth.accounts
SET email = NULL, anonymized_at = $2, updated_at = $2, auth_version = auth_version + 1
WHERE id = $1 AND deleted_at IS NOT NULL AND deleted_at <= $3 AND anonymized_at IS NULL
RETURNING id, email, role, status, created_at, updated_at, deleted_at, anonymized_at, auth_version;
