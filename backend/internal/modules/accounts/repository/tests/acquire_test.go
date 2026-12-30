package repository_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func TestAcquireExecutor(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	server := testutil.DisposablePostgres(t, ctx)
	cfg := server.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("ownership and context errors", func(t *testing.T) {
		db, release, err := postgres.AcquireExecutor(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		var got int
		if err := db.QueryRow(ctx, "SELECT 1").Scan(&got); err != nil || got != 1 {
			t.Fatalf("query on acquired executor: %d, %v", got, err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		deadline, stop := context.WithTimeout(ctx, 50*time.Millisecond)
		defer stop()
		for _, tc := range []struct {
			ctx  context.Context
			want error
		}{
			{canceled, context.Canceled}, {deadline, context.DeadlineExceeded},
		} {
			exec, done, err := postgres.AcquireExecutor(tc.ctx, pool)
			if done != nil {
				done()
			}
			if !errors.Is(err, tc.want) || exec != nil || done != nil {
				t.Fatalf("acquire on exhausted pool: got %v, want %v", err, tc.want)
			}
		}
		release()
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatal("connection still acquired")
		}
	})

	t.Run("borrowed transaction and pool affinity", func(t *testing.T) {
		err := postgres.NewRootTxManager(pool).WithTx(ctx, func(txCtx context.Context) error {
			op, cancel := context.WithTimeout(txCtx, time.Second)
			defer cancel()
			want, err := postgres.Executor(op, pool)
			if err != nil {
				return err
			}
			db, release, err := postgres.AcquireExecutor(op, pool)
			if err != nil {
				return err
			}
			release()
			if db != want || pool.Stat().AcquiredConns() != 1 {
				t.Fatal("expected borrowed transaction and one acquired connection")
			}
			_, release, err = postgres.AcquireExecutor(op, server)
			if release != nil {
				release()
			}
			if !errors.Is(err, postgres.ErrTxPoolMismatch) {
				t.Fatalf("foreign pool: %v", err)
			}
			var got int
			if err := db.QueryRow(op, "SELECT 1").Scan(&got); err != nil || got != 1 {
				t.Fatalf("query after borrowed release: %d, %v", got, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	pool.Close()
	t.Run("closed pool preserves cause", func(t *testing.T) {
		_, cause := pool.Acquire(ctx)
		_, release, err := postgres.AcquireExecutor(ctx, pool)
		if release != nil {
			release()
		}
		if cause == nil || !errors.Is(err, cause) || !errors.Is(err, postgres.ErrPoolUnavailable) {
			t.Fatalf("closed pool: got %v, want cause %v", err, cause)
		}
	})
}
