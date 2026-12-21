package app

import (
	"context"
	"database/sql"
	"errors"
	"github.com/redis/go-redis/v9"
	"log/slog"
	"net/http"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/health"
)

type Dependencies struct {
	DB      *sql.DB
	Cache   *redis.Client
	Storage *minio.Client
}
type feature struct {
	path  string
	mount func(chi.Router, Dependencies)
}

var features []feature

func (d Dependencies) check(ctx context.Context) error {
	if err := d.DB.PingContext(ctx); err != nil {
		return errors.New("PostgreSQL unavailable")
	}
	if err := d.Cache.Ping(ctx).Err(); err != nil {
		return errors.New("redis unavailable")
	}
	if _, err := d.Storage.ListBuckets(ctx); err != nil {
		return errors.New("S3 ListBuckets failed")
	}
	return nil
}
func router(d Dependencies) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Recoverer)
	health.Register(r, d.check)
	for _, f := range features {
		r.Route(f.path, func(sub chi.Router) { f.mount(sub, d) })
	}
	registerDocs(r)
	return r
}
func Run(ctx context.Context) error {
	if err := config.Load(); err != nil {
		return err
	}
	d := Dependencies{}

	db, err := config.Open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)
	d.DB = db

	d.Cache = redis.NewClient(&redis.Options{Addr: config.Env("REDIS_ADDR", "localhost:6379"), Password: config.Env("REDIS_PASSWORD", ""), ContextTimeoutEnabled: true})
	defer func() { _ = d.Cache.Close() }()

	secure, err := strconv.ParseBool(config.Env("S3_TLS", "false"))
	if err != nil {
		return err
	}
	storage, err := minio.New(config.Env("S3_ENDPOINT", "localhost:9000"), &minio.Options{
		Creds: credentials.NewStaticV4(config.Env("S3_ACCESS_KEY", ""), config.Env("S3_SECRET_KEY", ""), ""), Secure: secure})
	if err != nil {
		return err
	}
	d.Storage = storage

	check, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := d.check(check); err != nil {
		return err
	}
	s := http.Server{Addr: config.Env("HTTP_ADDR", "127.0.0.1:8080"), Handler: router(d), ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe() }()
	slog.Info("backend starting", "addr", s.Addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, end := context.WithTimeout(context.Background(), 10*time.Second)
		defer end()
		return s.Shutdown(stop)
	}
}
