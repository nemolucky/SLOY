SELECT id, first_name, last_name, middle_name, phone, telegram, created_at, updated_at
FROM users.users
WHERE id = $1;
