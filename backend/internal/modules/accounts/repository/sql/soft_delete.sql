UPDATE auth.accounts
SET deleted_at = $2, updated_at = $2
WHERE id = $1 AND status = 'active' AND deleted_at IS NULL AND anonymized_at IS NULL
RETURNING id, email, role, status, created_at, updated_at, deleted_at, anonymized_at;
