package postgres_test

import (
	"context"
	"errors"
	postgres "github.com/nemolucky/SLOY/backend/pkg/postgres"
	"strings"
	"testing"
	"time"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []postgres.Config{
		{MaxConns: 0},
		{MaxConns: 1, MinIdleConns: -1},
		{MaxConns: 1, MinIdleConns: 2},
		{MaxConns: 1, ConnMaxLifetime: -time.Second},
		{MaxConns: 1, ConnMaxIdleTime: -time.Second},
		{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute, DSN: "postgres://user:secret@localhost:invalid/db"},
	} {
		pool, err := postgres.New(context.Background(), cfg)
		if pool != nil {
			pool.Close()
			t.Fatal("unexpected pool for invalid configuration")
		}
		if err == nil {
			t.Fatal("expected configuration error")
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("credentials leaked in error")
		}
	}
}

func TestNewDoesNotRequireDatabase(t *testing.T) {
	pool, err := postgres.New(context.Background(), postgres.Config{
		DSN:             "postgres://user:secret@127.0.0.1:1/db?sslmode=disable",
		MaxConns:        3,
		ConnMaxLifetime: 20 * time.Minute,
		ConnMaxIdleTime: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := pool.Config()
	if cfg.MaxConns != 3 || cfg.MinIdleConns != 0 || cfg.MaxConnLifetime != 20*time.Minute || cfg.MaxConnIdleTime != time.Minute {
		t.Fatal("pool configuration was not applied")
	}
}

func TestNewErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		cfg  postgres.Config
		want error
	}{
		{postgres.Config{}, postgres.ErrInvalidMaxConns},
		{postgres.Config{MaxConns: 1, MinIdleConns: 2}, postgres.ErrInvalidMinIdleConns},
		{postgres.Config{MaxConns: 1, ConnMaxLifetime: -time.Second}, postgres.ErrInvalidConnectionDuration},
		{postgres.Config{MaxConns: 1, ConnMaxLifetime: 0, ConnMaxIdleTime: time.Minute}, postgres.ErrInvalidConnectionDuration},
		{postgres.Config{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: 0}, postgres.ErrInvalidConnectionDuration},
		{postgres.Config{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute, DSN: "postgres://user:secret@localhost:invalid/db"}, postgres.ErrInvalidDSN},
	} {
		_, err := postgres.New(context.Background(), tc.cfg)
		if !errors.Is(err, tc.want) {
			t.Fatalf("expected %v, got %v", tc.want, err)
		}
		var pgErr *postgres.Error
		if !errors.As(err, &pgErr) {
			t.Fatalf("expected typed postgres error, got %T", err)
		}
		if errors.Is(err, postgres.ErrCreatePool) {
			t.Fatal("invalid config classified as pool creation failure")
		}
	}
}

func TestErrorPreservesCause(t *testing.T) {
	err := &postgres.Error{Kind: postgres.ErrCreatePool, Cause: context.Canceled}
	if !errors.Is(err, postgres.ErrCreatePool) || !errors.Is(err, context.Canceled) {
		t.Fatal("error kind or underlying cause was lost")
	}
}
