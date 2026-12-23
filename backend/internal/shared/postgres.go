package shared

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func newPostgres(ctx context.Context, cfg config.PostgresConfig) (*pgxpool.Pool, error) {
	pool, err := postgres.New(ctx, postgres.Config{
		DSN:             cfg.ConnectionString(),
		MaxConns:        cfg.MaxConns,
		MinIdleConns:    cfg.MinIdleConns,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
		ConnMaxIdleTime: cfg.ConnMaxIdleTime,
	})
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("%w: %w", ErrPostgresUnavailable, err)
	}
	return pool, nil
}
