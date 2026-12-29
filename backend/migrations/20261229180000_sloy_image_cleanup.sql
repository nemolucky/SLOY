-- +goose Up
ALTER TABLE media.images
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN object_deleted_at timestamptz,
    ADD COLUMN upload_completed boolean NOT NULL DEFAULT false;

UPDATE media.images SET deleted_at = updated_at WHERE status = 'deleted';
UPDATE media.images SET upload_completed = true WHERE status = 'ready';

ALTER TABLE media.images
    ADD CONSTRAINT images_deleted_at_ck CHECK ((status = 'deleted') = (deleted_at IS NOT NULL)),
    ADD CONSTRAINT images_object_deleted_at_ck CHECK (
        object_deleted_at IS NULL OR (status = 'deleted' AND upload_completed AND object_deleted_at >= deleted_at)
    ),
    ADD CONSTRAINT images_upload_completed_ck CHECK (NOT upload_completed OR status IN ('ready', 'deleted'));

CREATE INDEX images_cleanup_objects_idx ON media.images (deleted_at, id)
    WHERE status = 'deleted' AND upload_completed AND object_deleted_at IS NULL;
CREATE INDEX images_cleanup_purge_idx ON media.images (object_deleted_at, id)
    WHERE status = 'deleted' AND object_deleted_at IS NOT NULL;
CREATE INDEX images_stale_pending_idx ON media.images (updated_at, id)
    WHERE status = 'pending';

-- +goose Down
DROP INDEX media.images_stale_pending_idx;
DROP INDEX media.images_cleanup_purge_idx;
DROP INDEX media.images_cleanup_objects_idx;
ALTER TABLE media.images
    DROP CONSTRAINT images_upload_completed_ck,
    DROP CONSTRAINT images_object_deleted_at_ck,
    DROP CONSTRAINT images_deleted_at_ck,
    DROP COLUMN upload_completed,
    DROP COLUMN object_deleted_at,
    DROP COLUMN deleted_at;
