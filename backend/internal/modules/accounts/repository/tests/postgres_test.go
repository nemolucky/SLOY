package repository_test

import (
	"context"
	"database/sql"
	"errors"
	repository "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/pressly/goose/v3"
)

func disposablePostgres(t *testing.T, ctx context.Context) *pgxpool.Pool {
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

// The DSN is built exclusively from the disposable Docker container.
func TestPostgresRepository(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 to create disposable PostgreSQL 18")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pool := disposablePostgres(t, ctx)
	repo := repository.NewPostgres(pool)
	t.Run("transactions", func(t *testing.T) { testTransactions(t, ctx, pool) })
	now := time.Now().UTC().Truncate(time.Microsecond)
	grace := 7 * 24 * time.Hour
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wantError := func(t *testing.T, got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	create := func(t *testing.T, email string) *domain.Account {
		t.Helper()
		a, err := repo.Create(ctx, email)
		must(t, err)
		return a
	}

	t.Run("closed PostgreSQL pool is unavailable", func(t *testing.T) {
		closed, err := pgxpool.NewWithConfig(ctx, pool.Config())
		must(t, err)
		closed.Close()
		_, err = usecase.New(repository.NewPostgres(closed)).Me(ctx, uuid.New())
		wantError(t, err, usecase.ErrRepositoryUnavailable)
	})

	t.Run("create and lookups", func(t *testing.T) {
		a := create(t, "lookup@example.test")
		if a.ID.Version() != 7 || a.Email == nil || *a.Email != "lookup@example.test" || a.Role != domain.RoleCustomer || a.Status != domain.StatusActive || a.CreatedAt.IsZero() || !a.UpdatedAt.Equal(a.CreatedAt) || a.IsDeleted() || a.IsAnonymized() {
			t.Fatalf("unexpected defaults: %+v", a)
		}
		byID, err := repo.GetByID(ctx, a.ID)
		must(t, err)
		byEmail, err := repo.GetByEmail(ctx, *a.Email)
		must(t, err)
		if byID.ID != a.ID || byEmail.ID != a.ID {
			t.Fatal("incorrect lookup")
		}
		_, err = repo.Create(ctx, *a.Email)
		wantError(t, err, domain.ErrAccountAlreadyExists)
		_, err = repo.GetByID(ctx, uuid.Nil)
		wantError(t, err, domain.ErrAccountNotFound)
		_, err = repo.GetByEmail(ctx, "missing@example.test")
		wantError(t, err, domain.ErrAccountNotFound)
		_, err = repo.SoftDelete(ctx, uuid.Nil, now, 1)
		wantError(t, err, domain.ErrAccountNotFound)
		canceled, stop := context.WithCancel(ctx)
		stop()
		_, err = repo.GetByID(canceled, a.ID)
		wantError(t, err, context.Canceled)
	})

	t.Run("concurrent create", func(t *testing.T) {
		start := make(chan struct{})
		result := make(chan error, 2)
		for range 2 {
			go func() { <-start; _, err := repo.Create(ctx, "duplicate@example.test"); result <- err }()
		}
		close(start)
		first, second := <-result, <-result
		if first != nil {
			first, second = second, first
		}
		must(t, first)
		wantError(t, second, domain.ErrAccountAlreadyExists)
	})

	t.Run("soft delete and restore", func(t *testing.T) {
		a := create(t, "restore@example.test")
		_, err := pool.Exec(ctx, "UPDATE auth.accounts SET role = 'admin' WHERE id = $1", a.ID)
		must(t, err)
		deleted, err := repo.SoftDelete(ctx, a.ID, now, 1)
		must(t, err)
		if deleted.AuthVersion != 2 || deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(now) || !deleted.UpdatedAt.Equal(now) {
			t.Fatal("deletion timestamps were not set")
		}
		_, err = repo.SoftDelete(ctx, a.ID, now.Add(time.Hour), 1)
		wantError(t, err, domain.ErrAccountDeleted)
		stored, err := repo.GetByEmail(ctx, *a.Email)
		must(t, err)
		if stored.AuthVersion != 2 || stored.DeletedAt == nil || !stored.DeletedAt.Equal(now) || !stored.UpdatedAt.Equal(now) {
			t.Fatal("repeated delete modified timestamps")
		}
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status = 'blocked' WHERE id = $1", a.ID)
		must(t, err)
		for _, at := range []time.Time{now.Add(grace), now.Add(grace + time.Second)} {
			_, err = repo.Restore(ctx, a.ID, at, at.Add(-grace), 2)
			wantError(t, err, domain.ErrRestorePeriodExpired)
		}
		before := now.Add(grace - time.Second)
		restored, err := repo.Restore(ctx, a.ID, before, before.Add(-grace), 2)
		must(t, err)
		if restored.AuthVersion != 3 || restored.IsDeleted() || !restored.IsBlocked() || restored.Role != domain.RoleAdmin || !restored.UpdatedAt.Equal(before) {
			t.Fatal("restore changed role/status or failed to update timestamps")
		}
	})

	t.Run("blocked account cannot be soft deleted", func(t *testing.T) {
		a := create(t, "blocked-delete@example.test")
		_, err := pool.Exec(ctx, "UPDATE auth.accounts SET status = 'blocked' WHERE id = $1", a.ID)
		must(t, err)
		_, err = repo.SoftDelete(ctx, a.ID, now, 1)
		wantError(t, err, domain.ErrAccountBlocked)
	})

	t.Run("batch and anonymization", func(t *testing.T) {
		at := now.Add(grace)
		a := create(t, "erase@example.test")
		b := create(t, "boundary@example.test")
		recent := create(t, "recent@example.test")
		_, err := repo.SoftDelete(ctx, a.ID, now.Add(-time.Second), 1)
		must(t, err)
		_, err = repo.SoftDelete(ctx, b.ID, now, 1)
		must(t, err)
		_, err = repo.SoftDelete(ctx, recent.ID, now.Add(time.Second), 1)
		must(t, err)
		batch, err := repo.ListPendingAnonymization(ctx, now, 1)
		must(t, err)
		if len(batch) != 1 || batch[0].ID != a.ID {
			t.Fatal("unexpected batch order or size")
		}
		_, err = repo.Anonymize(ctx, recent.ID, at, now)
		wantError(t, err, domain.ErrAccountStateConflict)
		erased, err := repo.Anonymize(ctx, a.ID, at, now)
		must(t, err)
		if erased.ID != a.ID || erased.Email != nil || !erased.IsDeleted() || erased.AnonymizedAt == nil || !erased.AnonymizedAt.Equal(at) || !erased.UpdatedAt.Equal(at) {
			t.Fatal("incorrect anonymization")
		}
		_, err = repo.Restore(ctx, a.ID, at, now, 2)
		wantError(t, err, domain.ErrAccountAnonymized)
		_, err = repo.SoftDelete(ctx, a.ID, at, 1)
		wantError(t, err, domain.ErrAccountAnonymized)
		stored, err := repo.GetByID(ctx, a.ID)
		must(t, err)
		if !stored.IsAnonymized() || stored.Email != nil {
			t.Fatal("anonymized account was hidden or changed")
		}
		batch, err = repo.ListPendingAnonymization(ctx, now, 10)
		must(t, err)
		if len(batch) != 1 || batch[0].ID != b.ID {
			t.Fatal("batch should contain only the remaining eligible account")
		}
		replacement := create(t, *a.Email)
		if replacement.ID == a.ID {
			t.Fatal("registration reused old UUID")
		}
	})

	t.Run("concurrent restore and anonymize", func(t *testing.T) {
		a := create(t, "race@example.test")
		_, err := repo.SoftDelete(ctx, a.ID, now, 1)
		must(t, err)
		start := make(chan struct{})
		restored, anonymized := make(chan error, 1), make(chan error, 1)
		// Two overlapping requests use timestamps on opposite sides of the deadline.
		go func() {
			<-start
			_, err := repo.Restore(ctx, a.ID, now.Add(grace-time.Second), now.Add(-time.Second), 2)
			restored <- err
		}()
		go func() { <-start; _, err := repo.Anonymize(ctx, a.ID, now.Add(grace), now); anonymized <- err }()
		close(start)
		restoreErr, anonymizeErr := <-restored, <-anonymized
		account, err := repo.GetByID(ctx, a.ID)
		must(t, err)
		if restoreErr == nil {
			wantError(t, anonymizeErr, domain.ErrAccountStateConflict)
			if account.IsDeleted() || account.IsAnonymized() {
				t.Fatal("restored account was anonymized")
			}
		} else {
			must(t, anonymizeErr)
			wantError(t, restoreErr, domain.ErrAccountAnonymized)
			if !account.IsDeleted() || !account.IsAnonymized() {
				t.Fatal("anonymized account was restored")
			}
		}
	})
}
