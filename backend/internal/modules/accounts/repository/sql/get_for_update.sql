SELECT id, email, role, status, created_at, updated_at, deleted_at, anonymized_at, auth_version
FROM auth.accounts
WHERE id = $1
FOR UPDATE;
