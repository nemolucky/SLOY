package usecase_test

import (
	"context"
	"errors"
	usecase "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

type emailRepositoryStub struct {
	usecase.Repository
	account domain.Account
	err     error
}

func (s emailRepositoryStub) GetByEmail(context.Context, string) (*domain.Account, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &s.account, nil
}

func TestEmailExists(t *testing.T) {
	deleted := time.Unix(1, 0)
	unavailable := errors.New("storage unavailable")
	for _, tc := range []struct {
		name    string
		account domain.Account
		err     error
		want    bool
		wantErr error
	}{
		{"active", domain.Account{Status: domain.StatusActive}, nil, true, nil},
		{"blocked", domain.Account{Status: domain.StatusBlocked}, nil, true, nil},
		{"soft-deleted", domain.Account{Status: domain.StatusActive, DeletedAt: &deleted}, nil, true, nil},
		{"email released by anonymization", domain.Account{}, domain.ErrAccountNotFound, false, nil},
		{"repository failure", domain.Account{}, unavailable, false, unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := usecase.New(emailRepositoryStub{account: tc.account, err: tc.err}).EmailExists(context.Background(), "owner@example.test")
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %t, %v; want %t, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
