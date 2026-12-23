package shared

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func TestNewPreservesPoolConfigError(t *testing.T) {
	shared, err := New(context.Background(), config.Config{StartupTimeout: time.Second})
	if shared != nil || !errors.Is(err, postgres.ErrInvalidMaxConns) {
		t.Fatalf("expected no shared clients and pool validation error, got %v, %v", shared, err)
	}
}

func TestNewCanceledStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	shared, err := New(ctx, config.Config{
		StartupTimeout: time.Second,
		Postgres: config.PostgresConfig{
			DSN:             "postgres://user:password@127.0.0.1:1/db?sslmode=disable",
			MaxConns:        1,
			ConnMaxLifetime: time.Minute,
			ConnMaxIdleTime: time.Minute,
		},
	})
	if shared != nil || !errors.Is(err, ErrPostgresUnavailable) || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled PostgreSQL startup with no shared clients, got %v, %v", shared, err)
	}
}
