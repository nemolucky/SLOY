INSERT INTO media.images (id, uploaded_by, object_key, visibility, status)
VALUES ($1, $2, $3, $4, 'pending')
RETURNING id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at, deleted_at, object_deleted_at, upload_completed;
