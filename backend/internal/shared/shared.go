package shared

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/redis/go-redis/v9"
)

type Shared struct {
	Postgres *pgxpool.Pool
	Redis    *redis.Client
	Minio    *minio.Client
}

func New(ctx context.Context, cfg config.Config) (*Shared, error) {
	if cfg.StartupTimeout <= 0 {
		return nil, fmt.Errorf("shared: StartupTimeout must be positive")
	}
	startupCtx, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()

	pool, err := newPostgres(startupCtx, cfg.Postgres)
	if err != nil {
		return nil, err
	}
	shared := &Shared{Postgres: pool, Redis: newRedis(cfg.Redis)}
	shared.Minio, err = newMinio(ctx, cfg.S3)
	if err != nil {
		_ = shared.Close()
		return nil, err
	}
	return shared, nil
}

func (s *Shared) Close() error {
	var err error
	if s.Redis != nil {
		err = s.Redis.Close()
	}
	if s.Postgres != nil {
		s.Postgres.Close()
	}
	return err
}
