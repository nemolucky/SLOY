package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

type CleanupCursor struct {
	At time.Time
	ID uuid.UUID
}

const cleanupColumns = "id, uploaded_by, object_key, content_type, size_bytes, visibility, status, created_at, updated_at, deleted_at, object_deleted_at, upload_completed"

const noImageReferences = `
 NOT EXISTS (SELECT 1 FROM catalog.product_images WHERE image_id = i.id)
 AND NOT EXISTS (SELECT 1 FROM chat.message_attachments WHERE image_id = i.id)`

func (r *Postgres) ListObjectsToDelete(ctx context.Context, after *CleanupCursor, limit int) ([]domain.Image, error) {
	const query = "SELECT " + cleanupColumns + `
 FROM media.images
 WHERE status='deleted' AND upload_completed AND object_deleted_at IS NULL
   AND ($1::timestamptz IS NULL OR (deleted_at,id)>($1,$2::uuid))
 ORDER BY deleted_at,id LIMIT $3`
	at, id := cleanupPosition(after)
	return r.listImages(ctx, "list objects to delete", query, limit, at, id)
}

func (r *Postgres) ListMetadataToPurge(ctx context.Context, cutoff time.Time, after *CleanupCursor, limit int) ([]domain.Image, error) {
	const query = "SELECT " + cleanupColumns + `
 FROM media.images
 WHERE status='deleted' AND object_deleted_at IS NOT NULL AND object_deleted_at <= $3
   AND ($1::timestamptz IS NULL OR (object_deleted_at,id)>($1,$2::uuid))
 ORDER BY object_deleted_at,id LIMIT $4`
	at, id := cleanupPosition(after)
	return r.listImages(ctx, "list metadata to purge", query, limit, at, id, cutoff)
}

func cleanupPosition(after *CleanupCursor) (*time.Time, uuid.UUID) {
	if after == nil {
		return nil, uuid.Nil
	}
	return &after.At, after.ID
}

// CheckObjectCleanup locks the image before checking references in a fresh READ COMMITTED statement.
func (r *Postgres) CheckObjectCleanup(ctx context.Context, id uuid.UUID) (string, error) {
	var key string
	err := postgres.NewRootTxManager(r.pool).WithTx(ctx, func(ctx context.Context) error {
		db, err := postgres.Executor(ctx, r.pool)
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL READ COMMITTED"); err != nil {
			return err
		}
		const lock = `SELECT object_key FROM media.images
   WHERE id=$1 AND status='deleted' AND upload_completed AND object_deleted_at IS NULL FOR UPDATE`
		err = db.QueryRow(ctx, lock, id).Scan(&key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var safe bool
		err = db.QueryRow(ctx, "SELECT "+noImageReferences+" FROM media.images i WHERE i.id=$1", id).Scan(&safe)
		if !safe {
			key = ""
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("images: authorize object cleanup: %w", err)
	}
	return key, nil
}

func (r *Postgres) ConfirmObjectDeleted(ctx context.Context, id uuid.UUID) (bool, error) {
	const query = `UPDATE media.images i SET object_deleted_at=GREATEST(clock_timestamp(), deleted_at)
 WHERE id=$1 AND status='deleted' AND upload_completed AND object_deleted_at IS NULL AND ` + noImageReferences
	return r.cleanupWrite(ctx, "confirm object deletion", query, id)
}

func (r *Postgres) PurgeMetadata(ctx context.Context, id uuid.UUID, cutoff time.Time) (bool, error) {
	const query = `DELETE FROM media.images i
 WHERE id=$1 AND status='deleted' AND object_deleted_at IS NOT NULL AND object_deleted_at <= $2 AND ` + noImageReferences
	return r.cleanupWrite(ctx, "purge metadata", query, id, cutoff)
}

func (r *Postgres) cleanupWrite(ctx context.Context, operation, query string, args ...any) (bool, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("images: %s: %w", operation, err)
	}
	return tag.RowsAffected() == 1, nil
}
