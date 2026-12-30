package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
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

//go:embed sql/get_for_update.sql
var getAccountForUpdateSQL string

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
	account, err := r.queryAccount(ctx, getAccountByIDSQL, id)
	return accountResult("get by ID", account, err)
}

func (r *Postgres) GetByEmail(ctx context.Context, email string) (*domain.Account, error) {
	account, err := r.queryAccount(ctx, getAccountByEmailSQL, email)
	return accountResult("get by email", account, err)
}

func (r *Postgres) SoftDelete(ctx context.Context, id uuid.UUID, now time.Time, authVersion int64) (*domain.Account, error) {
	account, err := r.queryAccount(ctx, softDeleteAccountSQL, id, now, authVersion)
	return r.updateResult(ctx, id, updatePolicy{
		operation: "soft delete", deleted: domain.ErrAccountDeleted, blocked: domain.ErrAccountBlocked,
	}, account, err)
}

func (r *Postgres) Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, authVersion int64) (*domain.Account, error) {
	account, err := r.queryAccount(ctx, restoreAccountSQL, id, now, cutoff, authVersion)
	return r.updateResult(ctx, id, updatePolicy{
		operation: "restore", deleted: domain.ErrRestorePeriodExpired, blocked: domain.ErrAccountBlocked,
	}, account, err)
}

func (r *Postgres) GetForUpdate(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	if db == r.pool {
		return nil, postgres.ErrTransactionRequired
	}
	account, err := scanAccount(db.QueryRow(ctx, getAccountForUpdateSQL, id))
	return accountResult("get for update", account, err)
}

func (r *Postgres) ListPendingAnonymization(ctx context.Context, cutoff time.Time, limit int, after *usecase.AnonymizationCandidate) ([]usecase.AnonymizationCandidate, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, fmt.Errorf("accounts: batch limit must be positive")
	}
	var afterTime *time.Time
	var afterID uuid.UUID
	if after != nil {
		afterTime, afterID = &after.DeletedAt, after.ID
	}
	rows, err := db.Query(ctx, listPendingAnonymizationSQL, cutoff, limit, afterTime, afterID)
	if err != nil {
		return nil, fmt.Errorf("accounts: list pending anonymization: %w", err)
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.AnonymizationCandidate, error) {
		var candidate usecase.AnonymizationCandidate
		err := row.Scan(&candidate.ID, &candidate.DeletedAt)
		return candidate, err
	})
	if err != nil {
		return nil, fmt.Errorf("accounts: list pending anonymization: %w", err)
	}
	return candidates, nil
}

func (r *Postgres) Anonymize(ctx context.Context, id uuid.UUID, now, cutoff time.Time) (*domain.Account, error) {
	account, err := r.queryAccount(ctx, anonymizeAccountSQL, id, now, cutoff)
	return r.updateResult(ctx, id, updatePolicy{
		operation: "anonymize", deleted: domain.ErrAccountStateConflict,
	}, account, err)
}

type updatePolicy struct {
	operation string
	deleted   error
	blocked   error
}

func (r *Postgres) queryAccount(ctx context.Context, query string, args ...any) (*domain.Account, error) {
	db, release, err := postgres.AcquireExecutor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	defer release()
	return scanAccount(db.QueryRow(ctx, query, args...))
}

func (r *Postgres) updateResult(ctx context.Context, id uuid.UUID, policy updatePolicy, account *domain.Account, err error) (*domain.Account, error) {
	if !errors.Is(err, pgx.ErrNoRows) {
		return accountResult(policy.operation, account, err)
	}

	// queryAccount has already released a standalone connection. A borrowed
	// transaction remains in ctx for the fallback read.
	current, err := r.GetByID(ctx, id)
	switch {
	case err != nil:
	case current.IsAnonymized():
		err = domain.ErrAccountAnonymized
	case current.IsDeleted():
		err = policy.deleted
	case policy.blocked != nil && current.IsBlocked():
		err = policy.blocked
	default:
		err = domain.ErrAccountStateConflict
	}
	return accountResult(policy.operation, nil, err)
}

func scanAccount(row pgx.Row) (*domain.Account, error) {
	var account domain.Account
	err := row.Scan(
		&account.ID, &account.Email, &account.Role, &account.Status,
		&account.CreatedAt, &account.UpdatedAt, &account.DeletedAt, &account.AnonymizedAt,
		&account.AuthVersion,
	)
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func accountResult(operation string, account *domain.Account, err error) (*domain.Account, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrAccountNotFound
	} else if postgres.ConnectionUnavailable(err) {
		err = fmt.Errorf("%w: %w", usecase.ErrRepositoryUnavailable, err)
	}
	if err != nil {
		return nil, fmt.Errorf("accounts: %s: %w", operation, err)
	}
	return account, nil
}
