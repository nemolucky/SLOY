SELECT id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at
FROM media.images
WHERE id = $1;
