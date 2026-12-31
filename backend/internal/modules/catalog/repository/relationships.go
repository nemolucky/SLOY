package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func (r *Postgres) ProductCategoryIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT category_id FROM catalog.product_categories WHERE product_id=$1 ORDER BY category_id", id)
	if err != nil {
		return nil, queryError("read product categories", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return ids, queryError("read product categories", err)
}

// ReplaceProductCategories preserves unchanged links. The caller locks the product first.
func (r *Postgres) ReplaceProductCategories(ctx context.Context, id uuid.UUID, ids []uuid.UUID) error {
	db, err := r.transaction(ctx)
	if err != nil {
		return err
	}
	if err := domain.ValidateCategoryIDs(ids); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
	WITH wanted AS (SELECT unnest($2::uuid[]) AS category_id), removed AS (
		DELETE FROM catalog.product_categories pc WHERE product_id=$1
		AND NOT EXISTS (SELECT 1 FROM wanted w WHERE w.category_id=pc.category_id)
	)
	INSERT INTO catalog.product_categories(product_id,category_id)
	SELECT $1,category_id FROM wanted ON CONFLICT (product_id,category_id) DO NOTHING
	`, id, ids)
	return queryError("replace product categories", err)
}

func (r *Postgres) ProductGallery(ctx context.Context, id uuid.UUID) ([]domain.ProductImage, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT image_id,sort_order FROM catalog.product_images
		WHERE product_id=$1 ORDER BY sort_order,image_id`, id)
	if err != nil {
		return nil, queryError("read product gallery", err)
	}
	images, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ProductImage, error) {
		var i domain.ProductImage
		err := row.Scan(&i.ImageID, &i.SortOrder)
		return i, err
	})
	return images, queryError("read product gallery", err)
}

// ReplaceProductGallery is a persistence primitive. Callers must acquire product
// and the image lifecycle locks required by the mutation. Pure reorder only
// needs the product lock because it keeps every existing reference.
func (r *Postgres) ReplaceProductGallery(ctx context.Context, id uuid.UUID, ids []uuid.UUID) error {
	db, err := r.transaction(ctx)
	if err != nil {
		return err
	}
	if _, err := domain.NewGallery(ids); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
	WITH wanted AS (
		SELECT image_id,(position-1)::integer AS sort_order
		FROM unnest($2::uuid[]) WITH ORDINALITY AS x(image_id,position)
	), removed AS (
		DELETE FROM catalog.product_images pi WHERE product_id=$1
		AND NOT EXISTS (SELECT 1 FROM wanted w WHERE w.image_id=pi.image_id)
	)
	INSERT INTO catalog.product_images(product_id,image_id,sort_order)
	SELECT $1,image_id,sort_order FROM wanted
	ON CONFLICT (product_id,image_id) DO UPDATE SET sort_order=excluded.sort_order
	WHERE product_images.sort_order <> excluded.sort_order
	`, id, ids)
	return queryError("replace product gallery", err)
}
