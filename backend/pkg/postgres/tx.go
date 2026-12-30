package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

var ErrTxPoolMismatch = errors.New("postgres: transaction belongs to a different pool")

var ErrTransactionRequired = errors.New("postgres: transaction required")
var ErrNestedTransaction = errors.New("postgres: outermost transaction required")

type txKey struct{}

type transaction struct {
	pool *pgxpool.Pool
	tx   pgx.Tx
}

func injectTx(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, txKey{}, transaction{pool: pool, tx: tx})
}

func extractTx(ctx context.Context) (transaction, bool) {
	tx, ok := ctx.Value(txKey{}).(transaction)
	return tx, ok
}

// RequireNoTransaction guards operations that need independently committed writes.
func RequireNoTransaction(ctx context.Context) error {
	if _, ok := extractTx(ctx); ok {
		return ErrNestedTransaction
	}
	return nil
}

func Executor(ctx context.Context, pool *pgxpool.Pool) (DBTX, error) {
	if current, ok := extractTx(ctx); ok {
		if current.pool != pool {
			return nil, ErrTxPoolMismatch
		}
		return current.tx, nil
	}
	return pool, nil
}

// AcquireExecutor borrows the transaction in ctx or acquires a pool connection.
// After a successful call, the caller must release the executor after its last
// use. Release is a no-op for a borrowed transaction and never ends it.
func AcquireExecutor(ctx context.Context, pool *pgxpool.Pool) (DBTX, func(), error) {
	db, err := Executor(ctx, pool)
	if err != nil {
		return nil, nil, err
	}
	if db != pool {
		return db, func() {}, nil
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			err = fmt.Errorf("%w: %w", ErrPoolUnavailable, err)
		}
		return nil, nil, err
	}
	return conn, conn.Release, nil
}

type TxManager struct {
	pool     *pgxpool.Pool
	rootOnly bool
}

func NewTxManager(pool *pgxpool.Pool) *TxManager {
	return &TxManager{pool: pool}
}

// NewRootTxManager owns the commit boundary for operations with post-commit work.
func NewRootTxManager(pool *pgxpool.Pool) *TxManager {
	return &TxManager{pool: pool, rootOnly: true}
}

func (m *TxManager) WithTx(ctx context.Context, fn func(context.Context) error) (err error) {
	if current, ok := extractTx(ctx); ok {
		if m.rootOnly {
			return ErrNestedTransaction
		}
		if current.pool != m.pool {
			return ErrTxPoolMismatch
		}
		return fn(ctx)
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin transaction: %w", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if rollbackErr := tx.Rollback(cleanup); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("postgres: rollback transaction: %w", rollbackErr))
		}
	}()

	if err := fn(injectTx(ctx, m.pool, tx)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit transaction: %w", err)
	}
	return nil
}
