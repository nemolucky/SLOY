package repository

import (
	"context"
	_ "embed"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

const categoryColumns = "id, parent_id, title, is_active, created_at, updated_at"

const (
	treeNamespace = 1397509977
	treeKey       = 1
)

//go:embed sql/hierarchy.sql
var hierarchySQL string

//go:embed sql/category_tree.sql
var categoryTreeSQL string

//go:embed sql/visible_products.sql
var visibleProductsSQL string

var visibleProducts = categoryTreeSQL + visibleProductsSQL

type CategoryState struct {
	domain.Category
	EffectiveActive bool
}

type Hierarchy struct {
	// Ancestors includes the requested category, first, then its parents.
	Ancestors []uuid.UUID
	// Descendants excludes the requested category.
	Descendants     []uuid.UUID
	Depth, Height   int
	EffectiveActive bool
}

func (r *Postgres) LockCategoryTree(ctx context.Context) error {
	return r.lockTree(ctx, "SELECT pg_advisory_xact_lock($1::integer,$2::integer)")
}

func (r *Postgres) LockCategoryTreeShared(ctx context.Context) error {
	return r.lockTree(ctx, "SELECT pg_advisory_xact_lock_shared($1::integer,$2::integer)")
}

func (r *Postgres) lockTree(ctx context.Context, statement string) error {
	db, err := r.transaction(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, statement, treeNamespace, treeKey)
	return queryError("lock category tree", err)
}

func (r *Postgres) CreateCategory(ctx context.Context, parent *uuid.UUID, title string) (domain.Category, error) {
	return r.category(ctx, "create category",
		"INSERT INTO catalog.categories(parent_id,title) VALUES ($1,$2) RETURNING "+categoryColumns, parent, title)
}

func (r *Postgres) GetCategory(ctx context.Context, id uuid.UUID) (domain.Category, error) {
	return r.category(ctx, "get category", "SELECT "+categoryColumns+" FROM catalog.categories WHERE id=$1", id)
}

func (r *Postgres) UpdateCategory(ctx context.Context, c domain.Category) (domain.Category, error) {
	return r.category(ctx, "update category", `UPDATE catalog.categories SET parent_id=$2,title=$3,is_active=$4,
		updated_at=clock_timestamp() WHERE id=$1 RETURNING `+categoryColumns, c.ID, c.ParentID, c.Title, c.IsActive)
}

func (r *Postgres) category(ctx context.Context, op, statement string, args ...any) (domain.Category, error) {
	var c domain.Category
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return c, err
	}
	err = db.QueryRow(ctx, statement, args...).Scan(&c.ID, &c.ParentID, &c.Title, &c.IsActive, &c.CreatedAt, &c.UpdatedAt)
	return c, queryError(op, missing(err, ErrCategoryNotFound))
}

func (r *Postgres) CategoryHierarchy(ctx context.Context, id uuid.UUID) (Hierarchy, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return Hierarchy{}, err
	}
	var h Hierarchy
	var valid bool
	err = db.QueryRow(ctx, hierarchySQL, id).Scan(&h.Ancestors, &h.Descendants, &h.Depth, &h.Height, &h.EffectiveActive, &valid)
	if err != nil {
		return Hierarchy{}, queryError("read category hierarchy", missing(err, ErrCategoryNotFound))
	}
	if !valid || h.Depth+h.Height-1 > 3 {
		return h, ErrInvalidTree
	}
	return h, nil
}

const categoryProjection = `
SELECT c.id,c.parent_id,c.title,c.is_active,c.created_at,c.updated_at,
       COALESCE(t.effective_active,false),t.id IS NOT NULL
FROM catalog.categories c LEFT JOIN category_tree t ON t.id=c.id`

func (r *Postgres) ListCategories(ctx context.Context) ([]CategoryState, error) {
	return r.categories(ctx, categoryTreeSQL+categoryProjection+" ORDER BY c.title,c.id")
}

func (r *Postgres) CategoriesByID(ctx context.Context, ids []uuid.UUID) ([]CategoryState, error) {
	return r.categories(ctx, categoryTreeSQL+categoryProjection+" WHERE c.id=ANY($1::uuid[]) ORDER BY c.title,c.id", ids)
}

func (r *Postgres) PublicCategories(ctx context.Context) ([]CategoryState, error) {
	return r.categories(ctx, visibleProducts+`
	SELECT c.id,c.parent_id,c.title,c.is_active,c.created_at,c.updated_at,true,true
	FROM category_tree c
	WHERE EXISTS (
		SELECT 1 FROM catalog.product_categories pc
		JOIN visible_products v ON v.id=pc.product_id
		JOIN category_tree member ON member.id=pc.category_id AND member.effective_active
		WHERE c.id=ANY(member.path)
	)
	ORDER BY c.title,c.id`)
}

func (r *Postgres) categories(ctx context.Context, statement string, args ...any) ([]CategoryState, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, statement, args...)
	if err != nil {
		return nil, queryError("read categories", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CategoryState, error) {
		var c CategoryState
		var valid bool
		err := row.Scan(&c.ID, &c.ParentID, &c.Title, &c.IsActive, &c.CreatedAt, &c.UpdatedAt, &c.EffectiveActive, &valid)
		if err == nil && !valid {
			err = ErrInvalidTree
		}
		return c, err
	})
	return result, queryError("read categories", err)
}
