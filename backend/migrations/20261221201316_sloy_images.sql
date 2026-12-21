-- +goose Up
CREATE TABLE media.images (
    id          UUID CONSTRAINT images_pk PRIMARY KEY DEFAULT uuidv7(),
    uploaded_by UUID NOT NULL,

    object_key   TEXT   NOT NULL,
    content_type TEXT,
    size_bytes   BIGINT,

    visibility TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending',

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT images_uploaded_by_fk FOREIGN KEY (uploaded_by)
        REFERENCES auth.accounts (id) ON DELETE RESTRICT,

    CONSTRAINT images_object_key_uq UNIQUE (object_key),

    CONSTRAINT images_object_key_nonblank_ck CHECK (object_key ~ '[^[:space:]]'),
    CONSTRAINT images_content_type_nonblank_ck CHECK (content_type ~ '[^[:space:]]'),
    CONSTRAINT images_visibility_ck CHECK (visibility IN ('public', 'private')),
    CONSTRAINT images_status_ck CHECK (status IN ('pending', 'ready', 'deleted')),
    CONSTRAINT images_size_ck CHECK (size_bytes > 0),

    -- Ready files must have complete metadata.
    CONSTRAINT images_ready_ck CHECK (
        status <> 'ready'
        OR (
            content_type IS NOT NULL
            AND size_bytes IS NOT NULL
            AND size_bytes > 0
        )
    )
);

-- +goose Down
DROP TABLE media.images;
