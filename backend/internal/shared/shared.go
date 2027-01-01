package shared

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	redisclient "github.com/nemolucky/SLOY/backend/pkg/redis"
	"github.com/redis/go-redis/v9"
)

type Shared struct {
	Postgres        *pgxpool.Pool
	Redis           *redis.Client
	BasketMutations *redis.Client
	Minio           *minio.Client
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
	shared := &Shared{
		Postgres: pool, Redis: newRedis(cfg.Redis),
		BasketMutations: redisclient.NewMutationClient(redisclient.Config{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password}),
	}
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
	if s.BasketMutations != nil {
		err = errors.Join(err, s.BasketMutations.Close())
	}
	if s.Postgres != nil {
		s.Postgres.Close()
	}
	return err
}
