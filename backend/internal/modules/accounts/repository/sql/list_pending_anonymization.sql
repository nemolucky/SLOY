SELECT id, email, role, status, created_at, updated_at, deleted_at, anonymized_at, auth_version
FROM auth.accounts
WHERE deleted_at <= $1 AND anonymized_at IS NULL
ORDER BY deleted_at, id
LIMIT $2;
