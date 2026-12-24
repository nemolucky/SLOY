-- +goose Up
ALTER TABLE users.users
    ALTER COLUMN first_name DROP NOT NULL,
    ALTER COLUMN last_name DROP NOT NULL;

-- +goose Down
-- PostgreSQL rejects rollback if any profile still has a NULL name.
ALTER TABLE users.users
    ALTER COLUMN first_name SET NOT NULL,
    ALTER COLUMN last_name SET NOT NULL;
