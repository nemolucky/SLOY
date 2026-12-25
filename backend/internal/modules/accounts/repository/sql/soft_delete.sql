UPDATE auth.accounts
SET deleted_at = $2, updated_at = $2, auth_version = auth_version + 1
WHERE id = $1 AND auth_version = $3 AND status = 'active' AND deleted_at IS NULL AND anonymized_at IS NULL
RETURNING id, email, role, status, created_at, updated_at, deleted_at, anonymized_at, auth_version;
