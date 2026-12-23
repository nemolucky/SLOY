package repository_test

import (
	"context"
	"errors"
	repository "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func testTransactions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	repo := repository.NewPostgres(pool)
	manager := postgres.NewTxManager(pool)
	requireError := func(t *testing.T, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	t.Run("commit and nesting", func(t *testing.T) {
		const email = "tx-commit@example.test"
		err := manager.WithTx(ctx, func(txCtx context.Context) error {
			account, err := repo.Create(txCtx, email)
			if err != nil {
				return err
			}
			_, err = repo.GetByEmail(ctx, email)
			requireError(t, err, domain.ErrAccountNotFound)
			return postgres.NewTxManager(pool).WithTx(txCtx, func(nested context.Context) error {
				original, err := postgres.Executor(txCtx, pool)
				if err != nil {
					return err
				}
				executor, err := postgres.Executor(nested, pool)
				if err != nil {
					return err
				}
				if original != executor {
					t.Error("nested call used a different transaction")
				}
				_, err = repo.GetByID(nested, account.ID)
				return err
			})
		})
		requireError(t, err, nil)
		_, err = repo.GetByEmail(ctx, email)
		requireError(t, err, nil)
	})

	callbackErr := errors.New("stop transaction")
	for _, name := range []string{"error", "nested error", "panic", "cancel", "commit failure"} {
		t.Run(name, func(t *testing.T) {
			email := map[string]string{
				"error": "tx-error@example.test", "nested error": "tx-nested@example.test",
				"panic": "tx-panic@example.test", "cancel": "tx-cancel@example.test",
				"commit failure": "tx-commit-failure@example.test",
			}[name]
			callbackCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			run := func() error {
				return manager.WithTx(callbackCtx, func(txCtx context.Context) error {
					if _, err := repo.Create(txCtx, email); err != nil {
						return err
					}
					switch name {
					case "nested error":
						return manager.WithTx(txCtx, func(context.Context) error { return callbackErr })
					case "panic":
						panic(callbackErr)
					case "cancel":
						cancel()
						return nil
					case "commit failure":
						db, err := postgres.Executor(txCtx, pool)
						if err != nil {
							return err
						}
						if _, err := db.Exec(txCtx, "SELECT 1 / 0"); err == nil {
							t.Error("expected statement failure")
						}
						return nil
					default:
						return callbackErr
					}
				})
			}
			switch name {
			case "panic":
				func() {
					defer func() {
						if got := recover(); got != callbackErr {
							t.Errorf("unexpected panic: %v", got)
						}
					}()
					_ = run()
				}()
			case "cancel":
				requireError(t, run(), context.Canceled)
			case "commit failure":
				requireError(t, run(), pgx.ErrTxCommitRollback)
			default:
				requireError(t, run(), callbackErr)
			}
			_, err := repo.GetByEmail(ctx, email)
			requireError(t, err, domain.ErrAccountNotFound)
		})
	}

	t.Run("foreign pool", func(t *testing.T) {
		other, err := pgxpool.NewWithConfig(ctx, pool.Config())
		requireError(t, err, nil)
		defer other.Close()
		err = manager.WithTx(ctx, func(txCtx context.Context) error {
			_, err := repository.NewPostgres(other).GetByEmail(txCtx, "tx-commit@example.test")
			requireError(t, err, postgres.ErrTxPoolMismatch)
			return postgres.NewTxManager(other).WithTx(txCtx, func(context.Context) error {
				t.Error("foreign pool callback ran")
				return nil
			})
		})
		requireError(t, err, postgres.ErrTxPoolMismatch)
	})
	t.Run("begin failure", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		requireError(t, manager.WithTx(canceled, func(context.Context) error {
			t.Error("callback ran after begin failure")
			return nil
		}), context.Canceled)
	})
}
