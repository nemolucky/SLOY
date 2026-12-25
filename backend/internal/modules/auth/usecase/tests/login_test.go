package usecase_test

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

func (d *registerDouble) GetByEmail(_ context.Context, email string) (*accounts.Account, error) {
	d.calls = append(d.calls, "get account")
	if email != d.email {
		return nil, errors.New("lookup used different email")
	}
	return d.account, d.lookupErr
}

func TestLogin(t *testing.T) {
	id := uuid.MustParse("33a392bc-661e-4da9-892a-a4cdab080882")
	active := &accounts.Account{AuthVersion: 1, ID: id, Status: accounts.StatusActive}
	now := time.Unix(1, 0)
	failure := errors.New("dependency unavailable")
	lookup := []string{"reserve", "get account"}
	issue := []string{"reserve", "get account", "generate", "hash", "create", "send"}
	for _, tc := range []struct {
		name              string
		double            registerDouble
		generateErr, want error
		calls             []string
	}{
		{name: "active", double: registerDouble{account: active}, calls: issue},
		{name: "missing", double: registerDouble{lookupErr: accounts.ErrAccountNotFound}, calls: lookup},
		{name: "blocked", double: registerDouble{account: &accounts.Account{Status: accounts.StatusBlocked}}, calls: lookup},
		{name: "deleted", double: registerDouble{account: &accounts.Account{Status: accounts.StatusActive, DeletedAt: &now}}, calls: lookup},
		{name: "anonymized", double: registerDouble{account: &accounts.Account{Status: accounts.StatusActive, AnonymizedAt: &now}}, calls: lookup},
		{name: "cooldown", double: registerDouble{reserveErr: domain.ErrRateLimitExceeded, wait: time.Minute}, want: domain.ErrRateLimitExceeded, calls: lookup[:1]},
		{name: "hourly limit", double: registerDouble{reserveErr: domain.ErrRateLimitExceeded, wait: time.Hour}, want: domain.ErrRateLimitExceeded, calls: lookup[:1]},
		{name: "rate storage failure", double: registerDouble{reserveErr: failure}, want: failure, calls: lookup[:1]},
		{name: "accounts failure", double: registerDouble{lookupErr: failure}, want: failure, calls: lookup},
		{name: "generator failure", double: registerDouble{account: active}, generateErr: failure, want: failure, calls: issue[:3]},
		{name: "challenge storage failure", double: registerDouble{account: active, createErr: failure}, want: failure, calls: issue[:5]},
		{name: "send failure", double: registerDouble{account: active, sendErr: failure}, want: failure, calls: append(append([]string{}, issue...), "delete")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := tc.double
			result, err := newTestUseCase(t, &d, tc.generateErr).Login(t.Context(), usecase.LoginInput{
				Email: " OWNER@EXAMPLE.TEST ", IP: netip.MustParseAddr("192.0.2.1"),
			})
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(d.calls, tc.calls) || d.email != "owner@example.test" {
				t.Fatalf("error %v, calls %v, email %q", err, d.calls, d.email)
			}
			if tc.want != nil {
				if result != nil {
					t.Fatal("failed request returned a challenge")
				}
				if d.sendErr != nil && d.deleted != d.challenge.ID {
					t.Fatal("challenge not cleaned up")
				}
				if d.reserveErr == domain.ErrRateLimitExceeded {
					var limited *usecase.RateLimitError
					if !errors.As(err, &limited) || limited.RetryAfter != d.wait {
						t.Fatal("retry delay missing")
					}
				}
				return
			}
			if result == nil || result.ChallengeID == uuid.Nil || result.ExpiresIn != 300 || result.ResendAfter != 60 {
				t.Fatal("incorrect challenge response")
			}
			if d.account == active && (d.challenge.ID != result.ChallengeID || d.challenge.Purpose != domain.OTPPurposeLogin ||
				d.challenge.AccountID == nil || *d.challenge.AccountID != id || d.challenge.SessionID != nil || d.sentCode != "012345") {
				t.Fatal("incorrect login challenge or email")
			}
		})
	}
	t.Run("invalid email", func(t *testing.T) {
		d := &registerDouble{}
		result, err := newTestUseCase(t, d, nil).Login(t.Context(), usecase.LoginInput{
			Email: "bad address", IP: netip.MustParseAddr("192.0.2.1"),
		})
		if result != nil || !errors.Is(err, usecase.ErrInvalidEmail) || len(d.calls) != 0 {
			t.Fatal("invalid email reached dependencies")
		}
	})
}
