-- +goose Up
CREATE TABLE chat.chats (
    id       UUID CONSTRAINT chats_pk PRIMARY KEY DEFAULT uuidv7(),
    order_id UUID NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT chats_order_id_fk FOREIGN KEY (order_id)
        REFERENCES orders.orders (id) ON DELETE RESTRICT,

    CONSTRAINT chats_order_id_uq UNIQUE (order_id)
);

CREATE TABLE chat.messages (
    id        UUID CONSTRAINT messages_pk PRIMARY KEY DEFAULT uuidv7(),
    chat_id   UUID NOT NULL,
    sender_id UUID NOT NULL,

    content    TEXT,
    read_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    kind              TEXT NOT NULL DEFAULT 'regular',
    client_message_id UUID NOT NULL,

    CONSTRAINT messages_chat_id_fk FOREIGN KEY (chat_id)
        REFERENCES chat.chats (id) ON DELETE RESTRICT,
    CONSTRAINT messages_sender_id_fk FOREIGN KEY (sender_id)
        REFERENCES auth.accounts (id) ON DELETE RESTRICT,

    CONSTRAINT messages_chat_id_sender_id_client_message_id_uq UNIQUE (chat_id, sender_id, client_message_id),

    CONSTRAINT messages_kind_ck CHECK (kind IN ('regular', 'order_reference'))
);

-- Each chat can contain at most one message with the original order references.
CREATE UNIQUE INDEX messages_order_reference_uq ON chat.messages (chat_id)
    WHERE kind = 'order_reference';

CREATE TABLE chat.message_attachments (
    message_id UUID    NOT NULL,
    image_id   UUID    NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT message_attachments_pk PRIMARY KEY (message_id, image_id),

    CONSTRAINT message_attachments_message_id_fk FOREIGN KEY (message_id)
        REFERENCES chat.messages (id) ON DELETE RESTRICT,
    CONSTRAINT message_attachments_image_id_fk FOREIGN KEY (image_id)
        REFERENCES media.images (id) ON DELETE RESTRICT,

    CONSTRAINT message_attachments_sort_order_ck CHECK (sort_order >= 0)
);

-- +goose Down
DROP TABLE chat.message_attachments;
DROP TABLE chat.messages;
DROP TABLE chat.chats;
