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

func TestCSRF(t *testing.T) {
	failure := errors.New("store unavailable")
	manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		want error
	}{
		{"validation", nil}, {"wrong", domain.ErrInvalidCSRFToken}, {"empty", domain.ErrInvalidCSRFToken},
		{"no stored token", domain.ErrInvalidCSRFToken}, {"missing session", domain.ErrSessionNotFound},
		{"expired session", domain.ErrSessionExpired}, {"foreign account", domain.ErrSessionAccountMismatch},
		{"Redis error", failure}, {"access", nil}, {"refresh", nil}, {"expired access", nil},
		{"invalid access", domain.ErrInvalidToken}, {"stale refresh", domain.ErrInvalidToken},
		{"revoked session", domain.ErrSessionNotFound}, {"blocked", accounts.ErrAccountBlocked},
		{"deleted", usecase.ErrAccountUnavailable}, {"Postgres error", failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, sid := uuid.New(), uuid.New()
			now := time.Now()
			pair, err := manager.IssueTokenPair(id, sid, accounts.RoleCustomer, now)
			if err != nil {
				t.Fatal(err)
			}
			account := &accounts.Account{AuthVersion: 1, ID: id, Role: accounts.RoleCustomer, Status: accounts.StatusActive}
			a := &refreshAccounts{current: account}
			s := &refreshSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, CSRFToken: "fixture-csrf",
				RefreshTokenHash: token.HashRefreshToken(pair.RefreshToken), ExpiresAt: now.Add(time.Hour)}}
			input := s.session.CSRFToken
			access, refresh := pair.AccessToken, pair.RefreshToken
			validate := true
			switch tc.name {
			case "wrong":
				input = "wrong"
			case "empty":
				input = ""
			case "no stored token":
				s.session.CSRFToken = ""
			case "missing session":
				s.readErr = domain.ErrSessionNotFound
			case "expired session":
				s.session.ExpiresAt = now
			case "foreign account":
				s.session.AccountID = uuid.New()
			case "Redis error":
				s.readErr = failure
				validate = false
			case "access":
				validate, refresh = false, ""
			case "refresh":
				validate, access = false, ""
			case "expired access":
				expired, err := manager.IssueTokenPair(id, sid, accounts.RoleCustomer, now.Add(-2*time.Minute))
				if err != nil {
					t.Fatal(err)
				}
				validate, access = false, expired.AccessToken
			case "invalid access":
				validate, access = false, "invalid"
			case "stale refresh":
				validate, access = false, ""
				s.session.RefreshTokenHash = token.HashRefreshToken("new token")
			case "revoked session":
				validate, access = false, ""
				s.readErr = domain.ErrSessionNotFound
			case "blocked":
				validate = false
				account.Status = accounts.StatusBlocked
			case "deleted":
				validate, access = false, ""
				account.DeletedAt = &now
			case "Postgres error":
				validate = false
				a.readErr = failure
			}
			before := *s.session
			deps, cfg := testutil.AuthFixture(t)
			deps.AccountStore, deps.Tokens, deps.Sessions = a, manager, s
			u := mustAuth(t, deps, cfg)
			if validate {
				err = u.ValidateCSRF(t.Context(), id, sid, input)
			} else {
				var got domain.Secret
				got, err = u.GetCSRFToken(t.Context(), access, refresh)
				if (tc.want == nil && got != s.session.CSRFToken) || (tc.want != nil && got != "") {
					t.Fatal("unexpected CSRF result")
				}
			}
			if !errors.Is(err, tc.want) || s.rotations != 0 || s.revoked != 0 || *s.session != before || s.reads > 1 {
				t.Fatalf("unexpected validation result or session changes: %v", err)
			}
		})
	}
}
