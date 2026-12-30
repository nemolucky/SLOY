package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

const productColumns = "id,title,description,price,unit,weight_grams,is_active,created_at,updated_at"

func scanProduct(row pgx.Row) (domain.Product, error) {
	var p domain.Product
	err := row.Scan(&p.ID, &p.Title, &p.Description, &p.Price, &p.Unit, &p.WeightGrams, &p.IsActive, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (r *Postgres) CreateProduct(ctx context.Context, p domain.Product) (domain.Product, error) {
	return r.product(ctx, "create product", `INSERT INTO catalog.products(title,description,price,unit,weight_grams)
	VALUES ($1,$2,$3,$4,$5) RETURNING `+productColumns, p.Title, p.Description, p.Price, p.Unit, p.WeightGrams)
}

func (r *Postgres) GetProduct(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	return r.product(ctx, "get product", "SELECT "+productColumns+" FROM catalog.products WHERE id=$1", id)
}

func (r *Postgres) UpdateProduct(ctx context.Context, p domain.Product) (domain.Product, error) {
	return r.product(ctx, "update product", `UPDATE catalog.products
	SET title=$2,description=$3,price=$4,unit=$5,weight_grams=$6,is_active=$7,updated_at=clock_timestamp()
	WHERE id=$1 RETURNING `+productColumns, p.ID, p.Title, p.Description, p.Price, p.Unit, p.WeightGrams, p.IsActive)
}

func (r *Postgres) GetProductForUpdate(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	db, err := r.transaction(ctx)
	if err != nil {
		return domain.Product{}, err
	}
	p, err := scanProduct(db.QueryRow(ctx, "SELECT "+productColumns+" FROM catalog.products WHERE id=$1 FOR UPDATE", id))
	return p, queryError("lock product", missing(err, domain.ErrProductNotFound))
}

// TouchProduct is used after a child-only mutation in the caller's product transaction.
func (r *Postgres) TouchProduct(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	db, err := r.transaction(ctx)
	if err != nil {
		return domain.Product{}, err
	}
	p, err := scanProduct(db.QueryRow(ctx, "UPDATE catalog.products SET updated_at=clock_timestamp() WHERE id=$1 RETURNING "+productColumns, id))
	return p, queryError("touch product", missing(err, domain.ErrProductNotFound))
}

func (r *Postgres) product(ctx context.Context, op, statement string, args ...any) (domain.Product, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return domain.Product{}, err
	}
	p, err := scanProduct(db.QueryRow(ctx, statement, args...))
	return p, queryError(op, missing(err, domain.ErrProductNotFound))
}
