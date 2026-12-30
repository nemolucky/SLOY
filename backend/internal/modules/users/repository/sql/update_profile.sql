UPDATE users.users
SET first_name = CASE WHEN $2 THEN $3 ELSE first_name END,
    last_name = CASE WHEN $4 THEN $5 ELSE last_name END,
    middle_name = CASE WHEN $6 THEN $7 ELSE middle_name END,
    phone = CASE WHEN $8 THEN $9 ELSE phone END,
    telegram = CASE WHEN $10 THEN $11 ELSE telegram END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, first_name, last_name, middle_name, phone, telegram, created_at, updated_at;
