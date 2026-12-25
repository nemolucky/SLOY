package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

func (r *Postgres) CreateProfile(ctx context.Context, accountID uuid.UUID) error {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, "INSERT INTO users.users (id) VALUES ($1)", accountID); err != nil {
		return fmt.Errorf("users: create profile: %w", err)
	}
	return nil
}

func (r *Postgres) DeleteProfile(ctx context.Context, accountID uuid.UUID) error {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, "DELETE FROM users.users WHERE id = $1", accountID); err != nil {
		return fmt.Errorf("users: delete profile: %w", err)
	}
	return nil
}
