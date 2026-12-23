UPDATE auth.accounts
SET deleted_at = NULL, updated_at = $2
WHERE id = $1 AND deleted_at > $3 AND anonymized_at IS NULL
RETURNING id, email, role, status, created_at, updated_at, deleted_at, anonymized_at;
