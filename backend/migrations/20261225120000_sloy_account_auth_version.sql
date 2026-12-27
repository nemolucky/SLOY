-- +goose Up
ALTER TABLE auth.accounts
    ADD COLUMN auth_version BIGINT NOT NULL DEFAULT 1
        CONSTRAINT accounts_auth_version_positive CHECK (auth_version > 0);

-- +goose Down
ALTER TABLE auth.accounts DROP COLUMN auth_version;
