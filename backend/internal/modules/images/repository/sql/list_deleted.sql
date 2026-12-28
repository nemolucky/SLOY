SELECT id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at
FROM media.images
WHERE status = 'deleted'
  AND ($1::timestamptz IS NULL OR (updated_at, id) > ($1, $2::uuid))
ORDER BY updated_at, id
LIMIT $3;
