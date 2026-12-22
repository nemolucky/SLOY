-- +goose Up
CREATE TABLE orders.orders (
    id           UUID CONSTRAINT orders_pk PRIMARY KEY DEFAULT uuidv7(),
    user_id      UUID NOT NULL,
    order_number TEXT NOT NULL,

    type   TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',

    description TEXT,
    comment     TEXT,

    recipient_name  TEXT NOT NULL,
    recipient_phone TEXT NOT NULL,

    fulfillment_type TEXT,
    delivery_address TEXT,
    total_price      BIGINT,
    fulfillment_at   TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    subtotal_price     BIGINT,
    adjustment_amount  BIGINT NOT NULL DEFAULT 0,
    approximate_budget TEXT,
    adjustment_reason  TEXT,

    status_version INTEGER NOT NULL DEFAULT 1,

    idempotency_key UUID    NOT NULL,
    request_hash    TEXT    NOT NULL,
    basket_revision UUID,
    cleanup_pending BOOLEAN NOT NULL DEFAULT FALSE,

    CONSTRAINT orders_user_id_fk FOREIGN KEY (user_id)
        REFERENCES auth.accounts (id) ON DELETE RESTRICT,

    CONSTRAINT orders_order_number_uq UNIQUE (order_number),
    CONSTRAINT orders_user_id_idempotency_key_uq UNIQUE (user_id, idempotency_key),
    CONSTRAINT orders_user_id_basket_revision_uq UNIQUE (user_id, basket_revision),

    CONSTRAINT orders_order_number_nonblank_ck CHECK (order_number ~ '[^[:space:]]'),
    CONSTRAINT orders_recipient_name_nonblank_ck CHECK (recipient_name ~ '[^[:space:]]'),
    CONSTRAINT orders_recipient_phone_nonblank_ck CHECK (recipient_phone ~ '[^[:space:]]'),
    CONSTRAINT orders_request_hash_nonblank_ck CHECK (request_hash ~ '[^[:space:]]'),
    CONSTRAINT orders_approximate_budget_nonblank_ck CHECK (approximate_budget ~ '[^[:space:]]'),
    CONSTRAINT orders_adjustment_reason_nonblank_ck CHECK (adjustment_reason ~ '[^[:space:]]'),
    CONSTRAINT orders_type_ck CHECK (type IN ('catalog', 'custom')),
    CONSTRAINT orders_status_ck CHECK (
        status IN ('pending', 'confirmed', 'in_progress', 'ready', 'completed', 'cancelled')
    ),
    CONSTRAINT orders_fulfillment_type_ck CHECK (fulfillment_type IN ('delivery', 'pickup')),
    CONSTRAINT orders_total_price_ck CHECK (total_price >= 0),
    CONSTRAINT orders_subtotal_price_ck CHECK (subtotal_price >= 0),
    CONSTRAINT orders_version_ck CHECK (status_version > 0),

    -- Custom orders use free-form details instead of a basket subtotal.
    CONSTRAINT orders_custom_ck CHECK (
        type <> 'custom'
        OR (
            description IS NOT NULL
            AND description ~ '[^[:space:]]'
            AND subtotal_price IS NULL
            AND basket_revision IS NULL
            AND adjustment_amount = 0
        )
    ),

    -- Catalog totals include the signed adjustment; a basket revision is required.
    CONSTRAINT orders_catalog_ck CHECK (
        type <> 'catalog'
        OR (
            subtotal_price IS NOT NULL
            AND total_price IS NOT NULL
            AND basket_revision IS NOT NULL
            AND fulfillment_type IS NOT NULL
            AND total_price::NUMERIC = subtotal_price::NUMERIC + adjustment_amount::NUMERIC
            AND approximate_budget IS NULL
        )
    ),

    -- A nonzero price adjustment needs an explanation.
    CONSTRAINT orders_adjustment_reason_ck CHECK (
        adjustment_amount = 0
        OR (
            adjustment_reason IS NOT NULL
            AND adjustment_reason ~ '[^[:space:]]'
        )
    ),

    -- Confirmed and later active stages require agreed fulfillment terms.
    CONSTRAINT orders_confirmed_terms_ck CHECK (
        status NOT IN ('confirmed', 'in_progress', 'ready', 'completed')
        OR (
            total_price IS NOT NULL
            AND fulfillment_at IS NOT NULL
            AND fulfillment_type IS NOT NULL
            AND (
                fulfillment_type <> 'delivery'
                OR (
                    delivery_address IS NOT NULL
                    AND delivery_address ~ '[^[:space:]]'
                )
            )
        )
    )
);

CREATE TABLE orders.order_items (
    id         UUID CONSTRAINT order_items_pk PRIMARY KEY DEFAULT uuidv7(),
    order_id   UUID NOT NULL,
    product_id UUID NOT NULL,

    product_title TEXT    NOT NULL,
    unit_price    BIGINT  NOT NULL,
    quantity      INTEGER NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    unit       TEXT        NOT NULL,

    CONSTRAINT order_items_order_id_fk FOREIGN KEY (order_id)
        REFERENCES orders.orders (id) ON DELETE RESTRICT,
    CONSTRAINT order_items_product_id_fk FOREIGN KEY (product_id)
        REFERENCES catalog.products (id) ON DELETE RESTRICT,

    CONSTRAINT order_items_order_id_product_id_uq UNIQUE (order_id, product_id),

    CONSTRAINT order_items_product_title_nonblank_ck CHECK (product_title ~ '[^[:space:]]'),
    CONSTRAINT order_items_price_ck CHECK (unit_price >= 0),
    CONSTRAINT order_items_quantity_ck CHECK (quantity > 0),
    CONSTRAINT order_items_unit_ck CHECK (unit IN ('piece', 'set'))
);

CREATE TABLE orders.order_status_history (
    id       UUID CONSTRAINT order_status_history_pk PRIMARY KEY DEFAULT uuidv7(),
    order_id UUID NOT NULL,

    previous_status TEXT,
    new_status      TEXT NOT NULL,

    changed_by UUID,
    comment    TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    version INTEGER NOT NULL,

    CONSTRAINT order_status_history_order_id_fk FOREIGN KEY (order_id)
        REFERENCES orders.orders (id) ON DELETE RESTRICT,
    CONSTRAINT order_status_history_changed_by_fk FOREIGN KEY (changed_by)
        REFERENCES auth.accounts (id) ON DELETE RESTRICT,

    CONSTRAINT order_status_history_order_id_version_uq UNIQUE (order_id, version),

    CONSTRAINT order_status_history_version_ck CHECK (version > 0),
    CONSTRAINT order_status_history_previous_status_ck CHECK (
        previous_status IN ('pending', 'confirmed', 'in_progress', 'ready', 'completed', 'cancelled')
    ),
    CONSTRAINT order_status_history_new_status_ck CHECK (
        new_status IN ('pending', 'confirmed', 'in_progress', 'ready', 'completed', 'cancelled')
    ),

    -- Version 1 opens the order; later versions record only allowed transitions.
    CONSTRAINT order_status_history_transition_ck CHECK (
        (
            version = 1
            AND previous_status IS NULL
            AND new_status = 'pending'
        )
        OR (
            version > 1
            AND previous_status IS NOT NULL
            AND (
                (
                    previous_status = 'pending'
                    AND new_status IN ('confirmed', 'cancelled')
                )
                OR (
                    previous_status = 'confirmed'
                    AND new_status IN ('in_progress', 'cancelled')
                )
                OR (
                    previous_status = 'in_progress'
                    AND new_status = 'ready'
                )
                OR (
                    previous_status = 'ready'
                    AND new_status = 'completed'
                )
            )
        )
    )
);

-- +goose Down
DROP TABLE orders.order_status_history;
DROP TABLE orders.order_items;
DROP TABLE orders.orders;
