package usecase_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

func TestAuthenticate(t *testing.T) {
	failure := errors.New("store unavailable")
	manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", 15*time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"valid", "current role", "missing session", "expired session", "invalid JWT", "refresh token",
		"foreign account", "blocked", "deleted", "anonymized", "missing account", "Redis error", "Postgres error"} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			id, sid := uuid.New(), uuid.New()
			pair, err := manager.IssueTokenPair(id, sid, accounts.RoleCustomer, now)
			if err != nil {
				t.Fatal(err)
			}
			account := accounts.Account{AuthVersion: 1, ID: id, Role: accounts.RoleCustomer, Status: accounts.StatusActive}
			a := &refreshAccounts{current: &account}
			s := &refreshSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, ExpiresAt: now.Add(time.Hour)}}
			raw := pair.AccessToken
			var want error
			lookups, sessions := 1, 1
			switch name {
			case "current role":
				account.Role = accounts.RoleAdmin
			case "missing session":
				s.readErr = domain.ErrSessionNotFound
				want = s.readErr
				lookups = 0
			case "expired session":
				s.session.ExpiresAt = now
				want = domain.ErrSessionExpired
				lookups = 0
			case "invalid JWT":
				raw = "bad-token"
				want = domain.ErrInvalidToken
				lookups, sessions = 0, 0
			case "refresh token":
				raw = pair.RefreshToken
				want = domain.ErrInvalidToken
				lookups, sessions = 0, 0
			case "foreign account":
				s.session.AccountID = uuid.New()
				want = domain.ErrSessionAccountMismatch
				lookups = 0
			case "blocked":
				account.Status = accounts.StatusBlocked
				want = accounts.ErrAccountBlocked
			case "deleted":
				account.DeletedAt = &now
				want = usecase.ErrAccountUnavailable
			case "anonymized":
				account.AnonymizedAt = &now
				want = usecase.ErrAccountUnavailable
			case "missing account":
				a.readErr = accounts.ErrAccountNotFound
				want = usecase.ErrAccountUnavailable
			case "Redis error":
				s.readErr = failure
				want = failure
				lookups = 0
			case "Postgres error":
				a.readErr = failure
				want = failure
			}
			original := *s.session
			deps, cfg := testutil.AuthFixture(t)
			deps.AccountStore, deps.Tokens, deps.Sessions = a, manager, s
			u := mustAuth(t, deps, cfg)
			principal, err := u.Authenticate(t.Context(), raw)
			if !errors.Is(err, want) || a.reads != lookups || s.reads != sessions || s.rotations != 0 || s.revoked != 0 || *s.session != original {
				t.Fatalf("got %v, session reads %d, account reads %d", err, s.reads, a.reads)
			}
			if want != nil {
				if principal != nil {
					t.Fatal("failed authentication returned a principal")
				}
			} else if principal == nil || principal.AccountID != id || principal.SessionID != sid || principal.Role != account.Role {
				t.Fatal("incorrect principal")
			}
		})
	}
}
