-- +goose Up
CREATE TABLE catalog.products (
    id UUID CONSTRAINT products_pk PRIMARY KEY DEFAULT uuidv7(),

    title       TEXT NOT NULL,
    description TEXT,

    price        BIGINT  NOT NULL,
    unit         TEXT    NOT NULL,
    weight_grams INTEGER,

    is_active BOOLEAN NOT NULL DEFAULT FALSE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT products_title_nonblank_ck CHECK (title ~ '[^[:space:]]'),
    CONSTRAINT products_price_ck CHECK (price >= 0),
    CONSTRAINT products_unit_ck CHECK (unit IN ('piece', 'set')),
    CONSTRAINT products_weight_ck CHECK (weight_grams > 0)
);

CREATE TABLE catalog.categories (
    id        UUID CONSTRAINT categories_pk PRIMARY KEY DEFAULT uuidv7(),
    parent_id UUID,
    title     TEXT NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT categories_parent_id_fk FOREIGN KEY (parent_id)
        REFERENCES catalog.categories (id) ON DELETE RESTRICT,

    CONSTRAINT categories_title_nonblank_ck CHECK (title ~ '[^[:space:]]'),

    -- Reject direct self-parenting; longer cycles are checked by the application.
    CONSTRAINT categories_self_parent_ck CHECK (parent_id <> id)
);

CREATE TABLE catalog.nutrition_facts (
    product_id UUID CONSTRAINT nutrition_facts_pk PRIMARY KEY,

    calories      NUMERIC(7, 2),
    protein       NUMERIC(7, 2),
    fat           NUMERIC(7, 2),
    carbohydrates NUMERIC(7, 2),

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT nutrition_facts_product_id_fk FOREIGN KEY (product_id)
        REFERENCES catalog.products (id) ON DELETE RESTRICT,

    -- Partial nutrition data is allowed, but an entirely empty row is not.
    CONSTRAINT nutrition_facts_not_empty_ck CHECK (num_nonnulls(calories, protein, fat, carbohydrates) > 0),
    CONSTRAINT nutrition_facts_calories_ck CHECK (
        calories >= 0
        AND calories <> 'NaN'::NUMERIC
    ),
    CONSTRAINT nutrition_facts_protein_ck CHECK (
        protein >= 0
        AND protein <> 'NaN'::NUMERIC
    ),
    CONSTRAINT nutrition_facts_fat_ck CHECK (
        fat >= 0
        AND fat <> 'NaN'::NUMERIC
    ),
    CONSTRAINT nutrition_facts_carbohydrates_ck CHECK (
        carbohydrates >= 0
        AND carbohydrates <> 'NaN'::NUMERIC
    )
);

CREATE TABLE catalog.product_categories (
    product_id  UUID NOT NULL,
    category_id UUID NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT product_categories_pk PRIMARY KEY (product_id, category_id),

    CONSTRAINT product_categories_product_id_fk FOREIGN KEY (product_id)
        REFERENCES catalog.products (id) ON DELETE RESTRICT,
    CONSTRAINT product_categories_category_id_fk FOREIGN KEY (category_id)
        REFERENCES catalog.categories (id) ON DELETE RESTRICT
);

CREATE TABLE catalog.product_images (
    product_id UUID    NOT NULL,
    image_id   UUID    NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT product_images_pk PRIMARY KEY (product_id, image_id),

    CONSTRAINT product_images_product_id_fk FOREIGN KEY (product_id)
        REFERENCES catalog.products (id) ON DELETE RESTRICT,
    CONSTRAINT product_images_image_id_fk FOREIGN KEY (image_id)
        REFERENCES media.images (id) ON DELETE RESTRICT,

    CONSTRAINT product_images_sort_order_ck CHECK (sort_order >= 0)
);

-- +goose Down
DROP TABLE catalog.product_images;
DROP TABLE catalog.product_categories;
DROP TABLE catalog.nutrition_facts;
DROP TABLE catalog.categories;
DROP TABLE catalog.products;
