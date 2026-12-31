-- +goose Up
ALTER TABLE catalog.categories
    ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE catalog.products
    DROP CONSTRAINT products_price_ck,
    ADD CONSTRAINT products_price_ck CHECK (price > 0);

-- +goose Down
ALTER TABLE catalog.products
    DROP CONSTRAINT products_price_ck,
    ADD CONSTRAINT products_price_ck CHECK (price >= 0);

-- Activity flags are lost on rollback.
ALTER TABLE catalog.categories DROP COLUMN is_active;
