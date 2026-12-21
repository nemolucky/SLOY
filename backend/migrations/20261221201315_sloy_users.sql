-- +goose Up
CREATE TABLE users.users (
    id UUID CONSTRAINT users_pk PRIMARY KEY,

    first_name  TEXT NOT NULL,
    last_name   TEXT NOT NULL,
    middle_name TEXT,

    phone    TEXT,
    telegram TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT users_id_fk FOREIGN KEY (id)
        REFERENCES auth.accounts (id) ON DELETE RESTRICT,

    CONSTRAINT users_first_name_nonblank_ck CHECK (first_name ~ '[^[:space:]]'),
    CONSTRAINT users_last_name_nonblank_ck CHECK (last_name ~ '[^[:space:]]'),
    CONSTRAINT users_middle_name_nonblank_ck CHECK (middle_name ~ '[^[:space:]]'),
    CONSTRAINT users_phone_nonblank_ck CHECK (phone ~ '[^[:space:]]'),
    CONSTRAINT users_telegram_nonblank_ck CHECK (telegram ~ '[^[:space:]]')
);

-- +goose Down
DROP TABLE users.users;
