-- +goose Up
ALTER TABLE auth.accounts
    DROP CONSTRAINT accounts_anonymization_delay_ck,
    ADD CONSTRAINT accounts_anonymization_delay_ck CHECK (
        anonymized_at IS NULL OR (deleted_at IS NOT NULL AND anonymized_at >= deleted_at)
    );

-- +goose Down
-- Fails if an account was anonymized with a grace period shorter than 168 hours.
ALTER TABLE auth.accounts
    DROP CONSTRAINT accounts_anonymization_delay_ck,
    ADD CONSTRAINT accounts_anonymization_delay_ck CHECK (
        anonymized_at IS NULL OR (deleted_at IS NOT NULL AND anonymized_at >= deleted_at + INTERVAL '168 hours')
    );
