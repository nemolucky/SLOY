package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

//go:embed sql/create_pending.sql
var createPendingSQL string

//go:embed sql/get_by_id.sql
var getByIDSQL string

//go:embed sql/mark_ready.sql
var markReadySQL string

//go:embed sql/mark_deleted.sql
var markDeletedSQL string

//go:embed sql/mark_pending_deleted.sql
var markPendingDeletedSQL string

//go:embed sql/list_stale_pending.sql
var listStalePendingSQL string

//go:embed sql/list_deleted.sql
var listDeletedSQL string

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

func (r *Postgres) CreatePending(ctx context.Context, id, uploadedBy uuid.UUID, objectKey string, visibility domain.Visibility) (*domain.Image, error) {
	pending := domain.Image{ID: id, UploadedBy: uploadedBy, ObjectKey: objectKey, Visibility: visibility, Status: domain.StatusPending}
	if err := pending.Validate(); err != nil {
		return nil, err
	}
	return r.queryImage(ctx, "create pending", createPendingSQL, id, uploadedBy, objectKey, visibility)
}

func (r *Postgres) GetByID(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
	return r.queryImage(ctx, "get by ID", getByIDSQL, id)
}

func (r *Postgres) MarkReady(ctx context.Context, id uuid.UUID, contentType string, sizeBytes int64) (*domain.Image, error) {
	if err := domain.ValidateReadyMetadata(contentType, sizeBytes); err != nil {
		return nil, err
	}
	image, err := r.queryImage(ctx, "mark ready", markReadySQL, id, contentType, sizeBytes)
	if !errors.Is(err, domain.ErrImageNotFound) {
		return image, err
	}
	if _, err := r.GetByID(ctx, id); err != nil {
		return nil, err
	}
	return nil, domain.ErrInvalidImageTransition
}

func (r *Postgres) MarkDeleted(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
	image, err := r.queryImage(ctx, "mark deleted", markDeletedSQL, id)
	if !errors.Is(err, domain.ErrImageNotFound) {
		return image, err
	}
	// A repeated or concurrent deletion returns the existing row without writing it.
	image, err = r.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if image.Status != domain.StatusDeleted {
		return nil, domain.ErrInvalidImageTransition
	}
	return image, nil
}

// MarkPendingDeleted changes only a pending row. changed confirms that this call committed the transition outside a transaction.
func (r *Postgres) MarkPendingDeleted(ctx context.Context, id uuid.UUID) (image *domain.Image, changed bool, err error) {
	image, err = r.queryImage(ctx, "mark pending deleted", markPendingDeletedSQL, id)
	if !errors.Is(err, domain.ErrImageNotFound) {
		return image, err == nil, err
	}
	image, err = r.GetByID(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if image.Status != domain.StatusDeleted {
		return nil, false, domain.ErrInvalidImageTransition
	}
	return image, false, nil
}

// DeletedCursor identifies the last item from a page ordered by (UpdatedAt, ID).
type DeletedCursor struct {
	UpdatedAt time.Time
	ID        uuid.UUID
}

func (r *Postgres) ListStalePending(ctx context.Context, cutoff time.Time, limit int) ([]domain.Image, error) {
	return r.listImages(ctx, "list stale pending", listStalePendingSQL, limit, cutoff)
}

// ListDeleted returns the page strictly after after, or the first page when after is nil.
func (r *Postgres) ListDeleted(ctx context.Context, after *DeletedCursor, limit int) ([]domain.Image, error) {
	var updatedAt *time.Time
	var id uuid.UUID
	if after != nil {
		updatedAt = &after.UpdatedAt
		id = after.ID
	}
	return r.listImages(ctx, "list deleted", listDeletedSQL, limit, updatedAt, id)
}

func (r *Postgres) queryImage(ctx context.Context, operation, query string, args ...any) (*domain.Image, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	if db == r.pool {
		conn, err := r.pool.Acquire(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			return nil, fmt.Errorf("images: %s: %w: %w", operation, postgres.ErrPoolUnavailable, err)
		}
		defer conn.Release()
		db = conn
	}
	image, err := scanImage(db.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrImageNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("images: %s: %w", operation, err)
	}
	return &image, nil
}

func (r *Postgres) listImages(ctx context.Context, operation, query string, limit int, args ...any) ([]domain.Image, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("images: %s: limit must be positive", operation)
	}
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("images: %s: %w", operation, err)
	}
	images, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Image, error) { return scanImage(row) })
	if err != nil {
		return nil, fmt.Errorf("images: %s: %w", operation, err)
	}
	return images, nil
}

func scanImage(row pgx.Row) (domain.Image, error) {
	var image domain.Image
	err := row.Scan(&image.ID, &image.UploadedBy, &image.ObjectKey, &image.ContentType, &image.SizeBytes, &image.Visibility, &image.Status, &image.CreatedAt, &image.UpdatedAt, &image.DeletedAt, &image.ObjectDeletedAt, &image.UploadCompleted)
	return image, err
}
