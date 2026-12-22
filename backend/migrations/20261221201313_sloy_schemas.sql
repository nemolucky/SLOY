-- SLOY domain schemas are separate from public starter tables.
-- All FK deletions are RESTRICT: dependent links must be removed explicitly;
-- historical accounts, products, orders and messages must not disappear implicitly.
-- updated_at is initialized here; subsequent updates belong to the application.
-- Down removes the new domain data; restore it from a backup if rollback is needed.
-- +goose Up
CREATE SCHEMA auth;
CREATE SCHEMA users;
CREATE SCHEMA media;
CREATE SCHEMA catalog;
CREATE SCHEMA orders;
CREATE SCHEMA chat;

-- +goose Down
DROP SCHEMA chat;
DROP SCHEMA orders;
DROP SCHEMA catalog;
DROP SCHEMA media;
DROP SCHEMA users;
DROP SCHEMA auth;
