package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

//go:embed sql/create.sql
var createAccountSQL string

//go:embed sql/get_by_id.sql
var getAccountByIDSQL string

//go:embed sql/get_by_email.sql
var getAccountByEmailSQL string

//go:embed sql/soft_delete.sql
var softDeleteAccountSQL string

//go:embed sql/restore.sql
var restoreAccountSQL string

//go:embed sql/list_pending_anonymization.sql
var listPendingAnonymizationSQL string

//go:embed sql/anonymize.sql
var anonymizeAccountSQL string

type Postgres struct {
	pool *pgxpool.Pool
}

var _ usecase.Repository = (*Postgres)(nil)

func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

func (r *Postgres) Create(ctx context.Context, email string) (*domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	account, err := scanAccount(db.QueryRow(ctx, createAccountSQL, email))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "accounts_email_uq" {
		return nil, domain.ErrAccountAlreadyExists
	}
	return accountResult("create", account, err)
}

func (r *Postgres) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	if db == r.pool {
		conn, err := r.pool.Acquire(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				err = fmt.Errorf("%w: %w", usecase.ErrRepositoryUnavailable, err)
			}
			return accountResult("get by ID", nil, err)
		}
		defer conn.Release()
		db = conn
	}
	account, err := scanAccount(db.QueryRow(ctx, getAccountByIDSQL, id))
	if connectionUnavailable(err) {
		err = fmt.Errorf("%w: %w", usecase.ErrRepositoryUnavailable, err)
	}
	return accountResult("get by ID", account, err)
}

func (r *Postgres) GetByEmail(ctx context.Context, email string) (*domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	account, err := scanAccount(db.QueryRow(ctx, getAccountByEmailSQL, email))
	return accountResult("get by email", account, err)
}

func (r *Postgres) SoftDelete(ctx context.Context, id uuid.UUID, now time.Time) (*domain.Account, error) {
	return r.update(ctx, "soft delete", id, domain.ErrAccountDeleted,
		softDeleteAccountSQL, now)
}

func (r *Postgres) Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time) (*domain.Account, error) {
	return r.update(ctx, "restore", id, domain.ErrRestorePeriodExpired,
		restoreAccountSQL, now, cutoff)
}

func (r *Postgres) ListPendingAnonymization(ctx context.Context, cutoff time.Time, limit int) ([]domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, fmt.Errorf("accounts: batch limit must be positive")
	}
	rows, err := db.Query(ctx, listPendingAnonymizationSQL, cutoff, limit)
	if err != nil {
		return nil, fmt.Errorf("accounts: list pending anonymization: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Account, error) {
		var account domain.Account
		err := scanAccountFields(row, &account)
		return account, err
	})
	if err != nil {
		return nil, fmt.Errorf("accounts: list pending anonymization: %w", err)
	}
	return accounts, nil
}

func (r *Postgres) Anonymize(ctx context.Context, id uuid.UUID, now, cutoff time.Time) (*domain.Account, error) {
	return r.update(ctx, "anonymize", id, domain.ErrAccountStateConflict,
		anonymizeAccountSQL, now, cutoff)
}

func (r *Postgres) update(ctx context.Context, operation string, id uuid.UUID, deletedError error, query string, times ...time.Time) (*domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	args := []any{id}
	for _, timestamp := range times {
		args = append(args, timestamp)
	}
	account, err := scanAccount(db.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		current, lookupErr := r.GetByID(ctx, id)
		switch {
		case lookupErr != nil:
			err = lookupErr
		case current.IsAnonymized():
			err = domain.ErrAccountAnonymized
		case current.IsDeleted():
			err = deletedError
		default:
			err = domain.ErrAccountStateConflict
		}
	}
	return accountResult(operation, account, err)
}

func scanAccount(row pgx.Row) (*domain.Account, error) {
	var account domain.Account
	if err := scanAccountFields(row, &account); err != nil {
		return nil, err
	}
	return &account, nil
}

func scanAccountFields(row pgx.Row, account *domain.Account) error {
	return row.Scan(&account.ID, &account.Email, &account.Role, &account.Status, &account.CreatedAt, &account.UpdatedAt, &account.DeletedAt, &account.AnonymizedAt)
}

func accountResult(operation string, account *domain.Account, err error) (*domain.Account, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrAccountNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("accounts: %s: %w", operation, err)
	}
	return account, nil
}

func connectionUnavailable(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
	}
	var networkErr *net.OpError
	return errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
