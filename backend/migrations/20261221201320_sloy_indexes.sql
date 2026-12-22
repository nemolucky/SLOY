-- +goose Up
CREATE INDEX orders_customer_created_idx ON orders.orders (user_id, created_at DESC, id DESC);

CREATE INDEX orders_queue_idx ON orders.orders (status, fulfillment_at, id);

CREATE INDEX messages_chat_created_idx ON chat.messages (chat_id, created_at DESC, id DESC);

-- Only unread incoming messages participate in unread counters.
CREATE INDEX messages_unread_idx ON chat.messages (chat_id, sender_id) WHERE read_at IS NULL;

CREATE INDEX product_categories_category_idx ON catalog.product_categories (category_id, product_id);

CREATE INDEX categories_parent_idx ON catalog.categories (parent_id);

CREATE INDEX product_images_image_idx ON catalog.product_images (image_id);

CREATE INDEX message_attachments_image_idx ON chat.message_attachments (image_id);

CREATE INDEX images_uploaded_by_idx ON media.images (uploaded_by);

CREATE INDEX order_items_product_idx ON orders.order_items (product_id);

CREATE INDEX order_status_history_actor_idx ON orders.order_status_history (changed_by);

CREATE INDEX messages_sender_idx ON chat.messages (sender_id);

-- +goose Down
DROP INDEX chat.messages_sender_idx;
DROP INDEX orders.order_status_history_actor_idx;
DROP INDEX orders.order_items_product_idx;
DROP INDEX media.images_uploaded_by_idx;
DROP INDEX chat.message_attachments_image_idx;
DROP INDEX catalog.product_images_image_idx;
DROP INDEX catalog.categories_parent_idx;
DROP INDEX catalog.product_categories_category_idx;
DROP INDEX chat.messages_unread_idx;
DROP INDEX chat.messages_chat_created_idx;
DROP INDEX orders.orders_queue_idx;
DROP INDEX orders.orders_customer_created_idx;
