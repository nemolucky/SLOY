-- Run with a read-only role against an authorized database snapshot.
BEGIN READ ONLY;
SET LOCAL statement_timeout = '30s';

WITH legacy AS (
    SELECT id,
           NOT upload_completed AS incomplete,
           content_type IS NULL OR content_type NOT IN ('image/jpeg', 'image/png') AS unsupported_mime,
           size_bytes IS NULL OR size_bytes <= 0 AS invalid_size
    FROM media.images
    WHERE status = 'ready'
)
SELECT id AS image_id, incomplete, unsupported_mime, invalid_size
FROM legacy
WHERE incomplete OR unsupported_mime OR invalid_size
ORDER BY id;

SELECT p.id AS product_id, pi.image_id, p.is_active
FROM catalog.product_images pi
JOIN catalog.products p ON p.id = pi.product_id
JOIN media.images i ON i.id = pi.image_id
WHERE i.status <> 'ready' OR i.visibility <> 'public' OR NOT i.upload_completed
   OR i.content_type IS NULL OR i.content_type NOT IN ('image/jpeg', 'image/png')
   OR i.size_bytes IS NULL OR i.size_bytes <= 0
ORDER BY p.id, pi.sort_order, pi.image_id;

SELECT n.product_id, p.is_active, n.calories, n.protein, n.fat, n.carbohydrates
FROM catalog.nutrition_facts n
JOIN catalog.products p ON p.id = n.product_id
WHERE n.calories NOT BETWEEN 0 AND 99999.99
   OR n.protein NOT BETWEEN 0 AND 100.00
   OR n.fat NOT BETWEEN 0 AND 100.00
   OR n.carbohydrates NOT BETWEEN 0 AND 100.00
   OR num_nonnulls(n.calories, n.protein, n.fat, n.carbohydrates) = 0
ORDER BY n.product_id;

COMMIT;
