package usecase_test

import (
	"errors"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

func TestRequestDelete(t *testing.T) {
	failure := errors.New("fixture failure")
	for _, tc := range []struct {
		name  string
		want  error
		calls []string
	}{
		{"success", nil, []string{"reserve", "create", "send"}},
		{"missing account", accounts.ErrAccountNotFound, nil},
		{"blocked", accounts.ErrAccountBlocked, nil},
		{"deleted", accounts.ErrAccountDeleted, nil},
		{"anonymized", accounts.ErrAccountAnonymized, nil},
		{"no email", accounts.ErrAccountStateConflict, nil},
		{"missing session", domain.ErrSessionNotFound, nil},
		{"expired session", domain.ErrSessionExpired, nil},
		{"foreign session", domain.ErrSessionAccountMismatch, nil},
		{"cooldown", domain.ErrRateLimitExceeded, []string{"reserve"}},
		{"hourly limit", domain.ErrRateLimitExceeded, []string{"reserve"}},
		{"Redis session failure", failure, nil},
		{"Redis create failure", failure, []string{"reserve", "create"}},
		{"mail failure", failure, []string{"reserve", "create", "send", "delete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, sid, now, email := uuid.New(), uuid.New(), time.Now(), "owner@example.test"
			a := &refreshAccounts{current: &accounts.Account{AuthVersion: 1, ID: id, Email: &email, Status: accounts.StatusActive}}
			s := &refreshSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, ExpiresAt: now.Add(time.Hour)}}
			d := &registerDouble{}
			switch tc.name {
			case "missing account":
				a.readErr = accounts.ErrAccountNotFound
			case "blocked":
				a.current.Status = accounts.StatusBlocked
			case "deleted":
				a.current.DeletedAt = &now
			case "anonymized":
				a.current.AnonymizedAt = &now
			case "no email":
				a.current.Email = nil
			case "missing session":
				s.readErr = domain.ErrSessionNotFound
			case "expired session":
				s.session.ExpiresAt = now
			case "foreign session":
				s.session.AccountID = uuid.New()
			case "cooldown":
				d.reserveErr, d.wait = domain.ErrRateLimitExceeded, time.Minute
			case "hourly limit":
				d.reserveErr, d.wait = domain.ErrRateLimitExceeded, time.Hour
			case "Redis session failure":
				s.readErr = failure
			case "Redis create failure":
				d.createErr = failure
			case "mail failure":
				d.sendErr = failure
			}
			before := *s.session
			deps, cfg := testutil.AuthFixture(t)
			deps.Limiter, deps.Challenges, deps.Mailer = d, d, d
			deps.GenerateOTP = func(int) (string, error) { return "012345", nil }
			deps.HashOTP = func(uuid.UUID, string) domain.Secret { return "fixture" }
			deps.AccountStore, deps.Sessions = a, s
			u := mustAuth(t, deps, cfg)
			got, err := u.RequestDelete(t.Context(), usecase.RequestDeleteInput{AccountID: id, SessionID: sid, IP: netip.MustParseAddr("192.0.2.1")})
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(d.calls, tc.calls) || *s.session != before || s.revoked != 0 || s.rotations != 0 {
				t.Fatalf("unexpected result: %v, calls %v", err, d.calls)
			}
			if tc.want == nil {
				c := d.challenge
				if got == nil || got.ChallengeID != c.ID || got.ExpiresIn != 300 || got.ResendAfter != 60 ||
					c.Email != email || c.Purpose != domain.OTPPurposeDelete || c.AccountID == nil || *c.AccountID != id ||
					c.SessionID == nil || *c.SessionID != sid || d.sentCode != "012345" {
					t.Fatal("incorrect delete challenge")
				}
			} else if got != nil {
				t.Fatal("failed request returned a challenge")
			}
			if tc.name == "mail failure" && d.deleted != d.challenge.ID {
				t.Fatal("challenge was not cleaned up")
			}
		})
	}
}
