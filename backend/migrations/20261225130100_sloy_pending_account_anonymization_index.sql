-- +goose Up
CREATE INDEX accounts_pending_anonymization_idx ON auth.accounts (deleted_at, id)
WHERE deleted_at IS NOT NULL AND anonymized_at IS NULL;

-- +goose Down
DROP INDEX auth.accounts_pending_anonymization_idx;
