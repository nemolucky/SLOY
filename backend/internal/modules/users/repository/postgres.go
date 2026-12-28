package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

//go:embed sql/get_by_id.sql
var getByIDSQL string

//go:embed sql/update_profile.sql
var updateProfileSQL string

var _ usecase.ProfileRepository = (*Postgres)(nil)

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

func (r *Postgres) GetByID(ctx context.Context, id uuid.UUID) (*domain.Profile, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	return scanProfile(db.QueryRow(ctx, getByIDSQL, id))
}

func (r *Postgres) UpdateProfile(ctx context.Context, id uuid.UUID, update usecase.ProfileUpdate) (*domain.Profile, error) {
	if !update.FirstName.Set && !update.LastName.Set && !update.MiddleName.Set && !update.Phone.Set && !update.Telegram.Set {
		return r.GetByID(ctx, id)
	}
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	return scanProfile(db.QueryRow(ctx, updateProfileSQL, id,
		update.FirstName.Set, update.FirstName.Value,
		update.LastName.Set, update.LastName.Value,
		update.MiddleName.Set, update.MiddleName.Value,
		update.Phone.Set, update.Phone.Value,
		update.Telegram.Set, update.Telegram.Value,
	))
}

func scanProfile(row pgx.Row) (*domain.Profile, error) {
	var p domain.Profile
	err := row.Scan(&p.ID, &p.FirstName, &p.LastName, &p.MiddleName, &p.Phone, &p.Telegram, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrProfileNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("users: scan profile: %w", err)
	}
	return &p, nil
}
