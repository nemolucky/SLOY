package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	DSN             string
	MaxConns        int32
	MinIdleConns    int32
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

func New(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	if cfg.MaxConns <= 0 {
		return nil, &Error{Kind: ErrInvalidMaxConns}
	}
	if cfg.MinIdleConns < 0 || cfg.MinIdleConns > cfg.MaxConns {
		return nil, &Error{Kind: ErrInvalidMinIdleConns}
	}
	if cfg.ConnMaxLifetime <= 0 || cfg.ConnMaxIdleTime <= 0 {
		return nil, &Error{Kind: ErrInvalidConnectionDuration}
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, &Error{Kind: ErrInvalidDSN}
	}
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinIdleConns = cfg.MinIdleConns
	poolCfg.MaxConnLifetime = cfg.ConnMaxLifetime
	poolCfg.MaxConnIdleTime = cfg.ConnMaxIdleTime
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, &Error{Kind: ErrCreatePool, Cause: err}
	}
	return pool, nil
}
