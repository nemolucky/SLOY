SELECT id, deleted_at
FROM auth.accounts
WHERE deleted_at IS NOT NULL
    AND anonymized_at IS NULL
    AND deleted_at <= $1
    AND ($3::timestamptz IS NULL OR (deleted_at, id) > ($3, $4))
ORDER BY deleted_at, id
LIMIT $2;
