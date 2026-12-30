package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
)

type meRepository struct {
	get func(context.Context, uuid.UUID) (*domain.Account, error)
}

func (r meRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return r.get(ctx, id)
}

func (meRepository) Create(context.Context, string) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected Create")
}

func (meRepository) GetByEmail(context.Context, string) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected GetByEmail")
}

func (meRepository) SoftDelete(context.Context, uuid.UUID, time.Time, int64) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected SoftDelete")
}

func (meRepository) Restore(context.Context, uuid.UUID, time.Time, time.Time, int64) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected Restore")
}

func (meRepository) GetForUpdate(context.Context, uuid.UUID) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected GetForUpdate")
}

func (meRepository) ListPendingAnonymization(context.Context, time.Time, int, *usecase.AnonymizationCandidate) ([]usecase.AnonymizationCandidate, error) {
	return nil, errors.New("Me test: unexpected ListPendingAnonymization")
}

func (meRepository) Anonymize(context.Context, uuid.UUID, time.Time, time.Time) (*domain.Account, error) {
	return nil, errors.New("Me test: unexpected Anonymize")
}

func TestMe(t *testing.T) {
	id, now, email := uuid.New(), time.Now(), "owner@example.test"
	active := domain.Account{ID: id, Role: domain.RoleCustomer, Status: domain.StatusActive, Email: &email}
	for _, tc := range []struct {
		name      string
		change    func(*domain.Account)
		lookupErr error
		want      error
	}{
		{name: "active"},
		{name: "admin", change: func(a *domain.Account) { a.Role = domain.RoleAdmin }},
		{name: "missing", lookupErr: domain.ErrAccountNotFound, want: domain.ErrAccountNotFound},
		{name: "blocked", change: func(a *domain.Account) { a.Status = domain.StatusBlocked }, want: domain.ErrAccountBlocked},
		{name: "deleted", change: func(a *domain.Account) { a.DeletedAt = &now }, want: domain.ErrAccountDeleted},
		{name: "anonymized", change: func(a *domain.Account) { a.AnonymizedAt = &now; a.DeletedAt = &now; a.Email = nil }, want: domain.ErrAccountAnonymized},
		{name: "unknown status", change: func(a *domain.Account) { a.Status = "unknown" }, want: domain.ErrAccountStateConflict},
		{name: "PostgreSQL unavailable", lookupErr: usecase.ErrRepositoryUnavailable, want: usecase.ErrRepositoryUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			account := active
			if tc.change != nil {
				tc.change(&account)
			}
			calls := 0
			svc := usecase.New(meRepository{get: func(gotCtx context.Context, gotID uuid.UUID) (*domain.Account, error) {
				calls++
				if gotCtx != ctx || gotID != id {
					t.Fatal("repository called with wrong context or account")
				}
				if tc.lookupErr != nil {
					return nil, tc.lookupErr
				}
				return &account, nil
			}})
			got, err := svc.Me(ctx, id)
			if calls != 1 || !errors.Is(err, tc.want) || (tc.want == nil && got != &account) || (tc.want != nil && got != nil) {
				t.Fatalf("unexpected result: %v, %d lookups", err, calls)
			}
		})
	}
}
