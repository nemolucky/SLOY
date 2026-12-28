package testutil

import (
	"context"
	"database/sql"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func DisposablePostgres(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "--detach", "--rm", "--label", "sloy.accounts-test=true", "--publish", "127.0.0.1::5432", "--env", "POSTGRES_USER=sloy_test", "--env", "POSTGRES_PASSWORD=sloy-test-only", "--env", "POSTGRES_DB=sloy_test", "postgres:18-alpine")
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "--force", id).CombinedOutput(); err != nil {
			t.Errorf("remove test container: %v: %s", err, out)
		}
	})
	address := docker("port", id, "5432/tcp")
	dsn := "postgres://sloy_test:sloy-test-only@" + address + "/sloy_test?sslmode=disable"
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for pool.Ping(ctx) != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpContext(ctx, db, filepath.Join("..", "..", "..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	return pool
}
