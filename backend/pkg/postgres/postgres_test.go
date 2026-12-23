package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []Config{
		{MaxConns: 0},
		{MaxConns: 1, MinIdleConns: -1},
		{MaxConns: 1, MinIdleConns: 2},
		{MaxConns: 1, ConnMaxLifetime: -time.Second},
		{MaxConns: 1, ConnMaxIdleTime: -time.Second},
		{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute, DSN: "postgres://user:secret@localhost:invalid/db"},
	} {
		pool, err := New(context.Background(), cfg)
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
	pool, err := New(context.Background(), Config{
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
		cfg  Config
		want error
	}{
		{Config{}, ErrInvalidMaxConns},
		{Config{MaxConns: 1, MinIdleConns: 2}, ErrInvalidMinIdleConns},
		{Config{MaxConns: 1, ConnMaxLifetime: -time.Second}, ErrInvalidConnectionDuration},
		{Config{MaxConns: 1, ConnMaxLifetime: 0, ConnMaxIdleTime: time.Minute}, ErrInvalidConnectionDuration},
		{Config{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: 0}, ErrInvalidConnectionDuration},
		{Config{MaxConns: 1, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute, DSN: "postgres://user:secret@localhost:invalid/db"}, ErrInvalidDSN},
	} {
		_, err := New(context.Background(), tc.cfg)
		if !errors.Is(err, tc.want) {
			t.Fatalf("expected %v, got %v", tc.want, err)
		}
		var pgErr *Error
		if !errors.As(err, &pgErr) {
			t.Fatalf("expected typed postgres error, got %T", err)
		}
		if errors.Is(err, ErrCreatePool) {
			t.Fatal("invalid config classified as pool creation failure")
		}
	}
}

func TestErrorPreservesCause(t *testing.T) {
	err := &Error{Kind: ErrCreatePool, Cause: context.Canceled}
	if !errors.Is(err, ErrCreatePool) || !errors.Is(err, context.Canceled) {
		t.Fatal("error kind or underlying cause was lost")
	}
}
