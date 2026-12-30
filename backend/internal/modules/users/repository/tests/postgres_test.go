package repository_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func set(value string) usecase.FieldUpdate {
	return usecase.FieldUpdate{Set: true, Value: &value}
}

func TestProfileRepository(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	pool := testutil.DisposablePostgres(t, ctx)
	repo := repository.NewPostgres(pool)
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	create := func(t *testing.T) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		must(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts(email) VALUES ($1) RETURNING id", uuid.NewString()+"@example.test").Scan(&id))
		must(t, repo.CreateProfile(ctx, id))
		return id
	}
	get := func(t *testing.T, id uuid.UUID) *domain.Profile {
		t.Helper()
		p, err := repo.GetByID(ctx, id)
		must(t, err)
		return p
	}

	t.Run("create empty and delete twice", func(t *testing.T) {
		id := create(t)
		p := get(t, id)
		if p.CreatedAt.IsZero() || *p != (domain.Profile{ID: id, CreatedAt: p.CreatedAt, UpdatedAt: p.CreatedAt}) {
			t.Fatal("unexpected empty profile")
		}
		if err := repo.CreateProfile(ctx, id); err == nil {
			t.Fatal("duplicate create succeeded")
		}
		must(t, repo.DeleteProfile(ctx, id))
		must(t, repo.DeleteProfile(ctx, id))
		if _, err := repo.GetByID(ctx, id); !errors.Is(err, domain.ErrProfileNotFound) {
			t.Fatalf("get deleted: %v", err)
		}
		if _, err := repo.UpdateProfile(ctx, id, usecase.ProfileUpdate{Phone: set("+79991234567")}); !errors.Is(err, domain.ErrProfileNotFound) {
			t.Fatalf("update deleted: %v", err)
		}
	})

	t.Run("update and clear nullable fields", func(t *testing.T) {
		id := create(t)
		before := get(t, id)
		update := usecase.ProfileUpdate{FirstName: set("Анна"), LastName: set("Ли"), MiddleName: set("Мария"), Phone: set("+79991234567"), Telegram: set("anna_1")}
		full, err := repo.UpdateProfile(ctx, id, update)
		must(t, err)
		want := domain.Profile{ID: id, FirstName: update.FirstName.Value, LastName: update.LastName.Value, MiddleName: update.MiddleName.Value, Phone: update.Phone.Value, Telegram: update.Telegram.Value, CreatedAt: before.CreatedAt, UpdatedAt: full.UpdatedAt}
		if !full.UpdatedAt.After(before.UpdatedAt) || !reflect.DeepEqual(full, &want) || !reflect.DeepEqual(get(t, id), full) {
			t.Fatal("unexpected full profile")
		}
		unchanged, err := repo.UpdateProfile(ctx, id, usecase.ProfileUpdate{})
		must(t, err)
		if !reflect.DeepEqual(unchanged, full) {
			t.Fatal("empty update changed profile")
		}
		for _, phone := range []usecase.FieldUpdate{set("+12025550123"), {Set: true}} {
			result, err := repo.UpdateProfile(ctx, id, usecase.ProfileUpdate{Phone: phone})
			must(t, err)
			if !result.UpdatedAt.After(want.UpdatedAt) {
				t.Fatal("updated_at did not advance")
			}
			want.Phone = phone.Value
			want.UpdatedAt = result.UpdatedAt
			if !reflect.DeepEqual(result, &want) || !reflect.DeepEqual(get(t, id), result) {
				t.Fatal("partial update mismatch")
			}
		}
	})

	t.Run("transaction rollback", func(t *testing.T) {
		id := create(t)
		before := get(t, id)
		rollback := errors.New("rollback")
		err := postgres.NewTxManager(pool).WithTx(ctx, func(txCtx context.Context) error {
			updated, err := repo.UpdateProfile(txCtx, id, usecase.ProfileUpdate{FirstName: set("Анна")})
			if err != nil {
				return err
			}
			read, err := repo.GetByID(txCtx, id)
			if err != nil {
				return err
			}
			if read.FirstName == nil || *read.FirstName != "Анна" || !reflect.DeepEqual(read, updated) {
				return errors.New("transaction did not see update")
			}
			return rollback
		})
		if !errors.Is(err, rollback) || !reflect.DeepEqual(get(t, id), before) {
			t.Fatalf("rollback failed: %v", err)
		}
	})

	t.Run("concurrent disjoint updates", func(t *testing.T) {
		id := create(t)
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, update := range []usecase.ProfileUpdate{{FirstName: set("Анна")}, {Telegram: set("anna_1")}} {
			go func() {
				<-start
				_, err := repo.UpdateProfile(ctx, id, update)
				results <- err
			}()
		}
		close(start)
		must(t, errors.Join(<-results, <-results))
		p := get(t, id)
		if p.FirstName == nil || *p.FirstName != "Анна" || p.Telegram == nil || *p.Telegram != "anna_1" {
			t.Fatal("lost concurrent update")
		}
	})
}
