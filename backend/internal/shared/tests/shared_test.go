package shared_test

import (
	"context"
	"errors"
	shared "github.com/nemolucky/SLOY/backend/internal/shared"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func TestNewPreservesPoolConfigError(t *testing.T) {
	deps, err := shared.New(context.Background(), config.Config{StartupTimeout: time.Second})
	if deps != nil || !errors.Is(err, postgres.ErrInvalidMaxConns) {
		t.Fatalf("expected no shared clients and pool validation error, got %v, %v", deps, err)
	}
}

func TestNewCanceledStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	deps, err := shared.New(ctx, config.Config{
		StartupTimeout: time.Second,
		Postgres: config.PostgresConfig{
			DSN:             "postgres://user:password@127.0.0.1:1/db?sslmode=disable",
			MaxConns:        1,
			ConnMaxLifetime: time.Minute,
			ConnMaxIdleTime: time.Minute,
		},
	})
	if deps != nil || !errors.Is(err, shared.ErrPostgresUnavailable) || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled PostgreSQL startup with no shared clients, got %v, %v", deps, err)
	}
}
