package usecase_test

import (
	"bytes"
	"context"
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

type logoutSessions struct {
	usecase.SessionsRepository
	session            *domain.Session
	readErr, revokeErr error
	reads, revokes     int
}

func (s *logoutSessions) GetByID(_ context.Context, id uuid.UUID) (*domain.Session, error) {
	s.reads++
	if s.readErr != nil {
		return nil, s.readErr
	}
	if s.session == nil || s.session.ID != id {
		return nil, domain.ErrSessionNotFound
	}
	return s.session, nil
}
func (s *logoutSessions) RevokeAuthenticated(_ context.Context, id, owner uuid.UUID, hash, csrf domain.Secret) error {
	s.revokes++
	if id != s.session.ID || owner != s.session.AccountID || csrf != s.session.CSRFToken {
		return errors.New("incorrect authenticated revocation arguments")
	}
	if s.revokeErr != nil {
		return s.revokeErr
	}
	if hash != s.session.RefreshTokenHash {
		return domain.ErrRefreshTokenMismatch
	}
	s.session = nil
	return nil
}

func TestLogout(t *testing.T) {
	manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", 15*time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("Redis unavailable")
	for _, name := range []string{"success and repeat", "missing session", "invalid JWT", "expired JWT", "access token",
		"wrong CSRF", "missing CSRF", "foreign account", "stale refresh", "Redis read error", "Redis revoke error"} {
		t.Run(name, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			id, sid := uuid.New(), uuid.New()
			if name == "expired JWT" {
				now = now.Add(-2 * time.Hour)
			}
			pair, err := manager.IssueTokenPair(id, sid, accounts.RoleCustomer, now)
			if err != nil {
				t.Fatal(err)
			}
			input := usecase.LogoutInput{RefreshToken: pair.RefreshToken, CSRFToken: "test-csrf"}
			s := &logoutSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, CSRFToken: input.CSRFToken, RefreshTokenHash: token.HashRefreshToken(pair.RefreshToken)}}
			var want error
			reads, revokes := 1, 0
			switch name {
			case "success and repeat":
				revokes = 1
			case "missing session":
				s.session = nil
				input.CSRFToken = ""
			case "invalid JWT":
				input.RefreshToken = "invalid"
				want = domain.ErrInvalidToken
				reads = 0
			case "expired JWT":
				want = domain.ErrTokenExpired
				reads = 0
			case "access token":
				input.RefreshToken = pair.AccessToken
				want = domain.ErrInvalidToken
				reads = 0
			case "wrong CSRF":
				input.CSRFToken = "wrong"
				want = domain.ErrInvalidCSRFToken
			case "missing CSRF":
				input.CSRFToken = ""
				want = domain.ErrInvalidCSRFToken
			case "foreign account":
				s.session.AccountID = uuid.New()
				want = domain.ErrSessionAccountMismatch
			case "stale refresh":
				s.session.RefreshTokenHash = token.HashRefreshToken("new")
				want = domain.ErrRefreshTokenMismatch
				revokes = 1
			case "Redis read error":
				s.readErr = failure
				want = failure
			case "Redis revoke error":
				s.revokeErr = failure
				want = failure
				revokes = 1
			}
			// No Accounts or transaction dependency. An accidental call would fail this test.
			deps, cfg := testutil.AuthFixture(t)
			deps.Tokens, deps.Sessions = manager, s
			r := mustAuth(t, deps, cfg)
			if err := r.Logout(t.Context(), input); !errors.Is(err, want) || s.reads != reads || s.revokes != revokes {
				t.Fatalf("got %v, reads=%d, revokes=%d; want %v", err, s.reads, s.revokes, want)
			}
			if name == "success and repeat" {
				if err := r.Logout(t.Context(), input); err != nil || s.session != nil || s.revokes != 1 {
					t.Fatal("logout is not idempotent")
				}
			} else if want != nil && s.session == nil {
				t.Fatal("failed logout removed the session")
			}
		})
	}
}
