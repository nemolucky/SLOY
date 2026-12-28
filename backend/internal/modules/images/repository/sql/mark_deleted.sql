UPDATE media.images
SET status = 'deleted', updated_at = clock_timestamp()
WHERE id = $1 AND status IN ('pending', 'ready')
RETURNING id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at;
