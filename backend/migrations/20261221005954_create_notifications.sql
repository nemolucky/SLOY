-- +goose Up
CREATE TABLE mod_notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name varchar(120) NOT NULL CHECK (length(trim(name)) > 0)
);

-- +goose Down
DROP TABLE mod_notifications;
