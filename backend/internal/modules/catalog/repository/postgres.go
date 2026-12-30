package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

var (
	ErrCategoryNotFound = errors.New("catalog category not found")
	ErrProductNotFound  = errors.New("catalog product not found")
	ErrInvalidTree      = errors.New("invalid catalog category tree")
	ErrInvalidList      = errors.New("invalid catalog list parameters")
	ErrInvalidNumeric   = errors.New("invalid stored catalog nutrition")
	ErrConstraint       = errors.New("catalog constraint violation")
	ErrUnavailable      = errors.New("catalog repository unavailable")
)

type Postgres struct{ pool *pgxpool.Pool }

func NewPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

func (r *Postgres) transaction(ctx context.Context) (postgres.DBTX, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err == nil && db == r.pool {
		return nil, postgres.ErrTransactionRequired
	}
	return db, err
}

func queryError(op string, err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	switch {
	case postgres.ConnectionUnavailable(err):
		err = errors.Join(ErrUnavailable, err)
	case errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23505" || pgErr.Code == "23514" || pgErr.Code == "23502"):
		err = errors.Join(ErrConstraint, err)
	}
	return fmt.Errorf("catalog: %s: %w", op, err)
}

func missing(err, kind error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.Join(kind, err)
	}
	return err
}
