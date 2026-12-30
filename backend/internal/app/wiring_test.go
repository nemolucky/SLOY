package app

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
	"github.com/redis/go-redis/v9"
)

func TestAssembleApplicationRejectsMissingDependencies(t *testing.T) {
	log := slog.Default()
	provider := mail.NewLogProvider(log)
	for _, tc := range []struct {
		name     string
		deps     shared.Shared
		provider *mail.LogProvider
		want     string
	}{
		{"missing PostgreSQL", shared.Shared{Redis: new(redis.Client), Minio: new(minio.Client)}, provider, "PostgreSQL"},
		{"missing Redis", shared.Shared{Postgres: new(pgxpool.Pool), Minio: new(minio.Client)}, provider, "Redis"},
		{"missing S3", shared.Shared{Postgres: new(pgxpool.Pool), Redis: new(redis.Client)}, provider, "S3"},
		{"missing mail", shared.Shared{Postgres: new(pgxpool.Pool), Redis: new(redis.Client), Minio: new(minio.Client)}, nil, "mail provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, err := assembleApplication(config.Config{}, &tc.deps, tc.provider, log)
			if app != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("assembly = %v, %v, want error naming %s", app, err, tc.want)
			}
		})
	}
}

func TestServeHTTP(t *testing.T) {
	t.Run("startup failure", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		server := &http.Server{Addr: "invalid address", ReadHeaderTimeout: time.Second}
		if err := serveHTTP(ctx, server, time.Second, slog.Default()); err == nil {
			t.Fatal("invalid listen address accepted")
		}
	})

	t.Run("cancel shuts down", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		server := &http.Server{Addr: "127.0.0.1:0", ReadHeaderTimeout: time.Second}
		stopped := make(chan struct{})
		server.RegisterOnShutdown(func() { close(stopped) })
		if err := serveHTTP(ctx, server, time.Second, slog.Default()); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("shutdown hook was not called")
		}
	})
}
