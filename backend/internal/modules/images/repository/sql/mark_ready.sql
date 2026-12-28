UPDATE media.images
SET status = 'ready', content_type = $2, size_bytes = $3, updated_at = clock_timestamp()
WHERE id = $1 AND status = 'pending'
RETURNING id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at;
