package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func (r *Postgres) transaction(ctx context.Context) (postgres.DBTX, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err == nil && db == r.pool {
		return nil, postgres.ErrTransactionRequired
	}
	return db, err
}

func (r *Postgres) SetReadCommitted(ctx context.Context) error {
	db, err := r.transaction(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL READ COMMITTED")
	if err != nil {
		return fmt.Errorf("images: set transaction isolation: %w", err)
	}
	return nil
}

func (r *Postgres) LockImages(ctx context.Context, ids []uuid.UUID) ([]domain.Image, error) {
	db, err := r.transaction(ctx)
	if err != nil {
		return nil, err
	}
	const query = "SELECT " + cleanupColumns + " FROM media.images WHERE id=ANY($1::uuid[]) ORDER BY id FOR UPDATE"
	rows, err := db.Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("images: lock rows: %w", err)
	}
	images, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Image, error) { return scanImage(row) })
	if err != nil {
		return nil, fmt.Errorf("images: lock rows: %w", err)
	}
	if len(images) != len(ids) {
		return nil, domain.ErrImageNotFound
	}
	return images, nil
}

// MarkUnreferencedReadyDeleted requires the caller to hold the image row lock
// under READ COMMITTED. This separate statement takes its snapshot after the lock.
func (r *Postgres) MarkUnreferencedReadyDeleted(ctx context.Context, id uuid.UUID) error {
	db, err := r.transaction(ctx)
	if err != nil {
		return err
	}
	const query = `UPDATE media.images i
 SET status='deleted', deleted_at=statement_timestamp(), updated_at=statement_timestamp()
 WHERE id=$1 AND status='ready' AND visibility='public' AND upload_completed AND ` + noImageReferences
	tag, err := db.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("images: delete unreferenced ready image: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrImageReferenced
	}
	return nil
}

func (r *Postgres) HasReferences(ctx context.Context, id uuid.UUID) (bool, error) {
	db, err := r.transaction(ctx)
	if err != nil {
		return false, err
	}
	var referenced bool
	err = db.QueryRow(ctx, "SELECT NOT ("+noImageReferences+") FROM media.images i WHERE id=$1", id).Scan(&referenced)
	if err != nil {
		return false, fmt.Errorf("images: check references: %w", err)
	}
	return referenced, nil
}

func (r *Postgres) ListPublicReady(ctx context.Context, unusedOnly bool, offset, limit int) ([]domain.PublicImageEntry, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	const query = `SELECT id, content_type, size_bytes, created_at, NOT (` + noImageReferences + `)
 FROM media.images i
 WHERE status='ready' AND visibility='public' AND upload_completed
   AND content_type IN ('image/jpeg','image/png') AND size_bytes > 0 AND (NOT $1 OR (` + noImageReferences + `))
 ORDER BY created_at DESC,id DESC OFFSET $2 LIMIT $3`
	rows, err := db.Query(ctx, query, unusedOnly, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("images: list public ready: %w", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.PublicImageEntry, error) {
		var entry domain.PublicImageEntry
		err := row.Scan(&entry.ID, &entry.ContentType, &entry.SizeBytes, &entry.CreatedAt, &entry.IsReferenced)
		return entry, err
	})
	if err != nil {
		return nil, fmt.Errorf("images: list public ready: %w", err)
	}
	return result, nil
}
