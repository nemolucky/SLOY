SELECT id, email, role, status, created_at, updated_at, deleted_at, anonymized_at
FROM auth.accounts
WHERE email = $1;
