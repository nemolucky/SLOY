-- +goose Up
CREATE TABLE auth.accounts (
    id    UUID CONSTRAINT accounts_pk PRIMARY KEY DEFAULT uuidv7(),
    email TEXT,

    role   TEXT NOT NULL DEFAULT 'customer',
    status TEXT NOT NULL DEFAULT 'active',

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    deleted_at    TIMESTAMPTZ,
    anonymized_at TIMESTAMPTZ,

    CONSTRAINT accounts_email_uq UNIQUE (email),

    CONSTRAINT accounts_email_nonblank_ck CHECK (email ~ '[^[:space:]]'),

    -- Keep email canonical so ordinary uniqueness also prevents case variants.
    CONSTRAINT accounts_email_canonical_ck CHECK (
        email = lower(email)
        AND email !~ '^[[:space:]]|[[:space:]]$'
    ),
    CONSTRAINT accounts_role_ck CHECK (role IN ('customer', 'admin')),
    CONSTRAINT accounts_status_ck CHECK (status IN ('active', 'blocked')),

    -- Release the email only when the account is anonymized.
    CONSTRAINT accounts_email_anonymization_ck CHECK ((email IS NULL) = (anonymized_at IS NOT NULL)),

    -- Anonymization requires at least 168 hours after deletion.
    CONSTRAINT accounts_anonymization_delay_ck CHECK (
        anonymized_at IS NULL
        OR (
            deleted_at IS NOT NULL
            AND anonymized_at >= deleted_at + INTERVAL '168 hours'
        )
    )
);

-- +goose Down
DROP TABLE auth.accounts;
