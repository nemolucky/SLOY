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

type refreshSessions struct {
	usecase.SessionsRepository
	session                   *domain.Session
	readErr, rotateErr        error
	reads, rotations, revoked int
	change                    usecase.SessionRotation
}

func (s *refreshSessions) GetByID(context.Context, uuid.UUID) (*domain.Session, error) {
	s.reads++
	return s.session, s.readErr
}
func (s *refreshSessions) Rotate(_ context.Context, change usecase.SessionRotation) error {
	s.rotations++
	s.change = change
	return s.rotateErr
}
func (s *refreshSessions) Revoke(_ context.Context, id, owner uuid.UUID) error {
	if id != s.session.ID || owner != s.session.AccountID {
		return errors.New("incorrect session revoked")
	}
	s.revoked++
	return nil
}

type refreshAccounts struct {
	usecase.AccountStore
	current, latest     *accounts.Account
	readErr, recheckErr error
	reads               int
}

func (a *refreshAccounts) GetByID(_ context.Context, id uuid.UUID) (*accounts.Account, error) {
	a.reads++
	if id != a.current.ID {
		return nil, errors.New("incorrect account lookup")
	}
	if a.reads == 1 {
		return a.current, a.readErr
	}
	return a.latest, a.recheckErr
}

func TestRefresh(t *testing.T) {
	failure := errors.New("service unavailable")
	for _, name := range []string{"success", "invalid JWT", "expired JWT", "access token", "missing session", "expired session",
		"foreign account", "wrong CSRF", "missing CSRF", "blocked", "deleted", "anonymized", "missing account", "PostgreSQL failure",
		"JWT issue failure", "Redis rotate failure", "reuse", "role changed", "blocked after rotate", "PostgreSQL failure after rotate"} {
		t.Run(name, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			id, sid := uuid.New(), uuid.New()
			email := "owner@example.test"
			account := accounts.Account{AuthVersion: 1, ID: id, Email: &email, Role: accounts.RoleAdmin, Status: accounts.StatusActive}
			latest := account
			a := &refreshAccounts{current: &account, latest: &latest}
			manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
				base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", 15*time.Minute, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			issuedAt := now.Add(-time.Minute)
			if name == "expired JWT" {
				issuedAt = now.Add(-2 * time.Hour)
			}
			previous, err := manager.IssueTokenPair(id, sid, accounts.RoleCustomer, issuedAt)
			if err != nil {
				t.Fatal(err)
			}
			s := &refreshSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, CSRFToken: "test-csrf",
				RefreshTokenHash: token.HashRefreshToken(previous.RefreshToken), CreatedAt: issuedAt, ExpiresAt: now.Add(time.Hour)}}
			input := usecase.RefreshInput{RefreshToken: previous.RefreshToken, CSRFToken: s.session.CSRFToken}
			var tokens usecase.TokenManager = manager
			var want error
			wantReads, wantAccounts, wantRotate, wantRevoke := 1, 1, 0, 0
			switch name {
			case "success":
				wantAccounts, wantRotate = 2, 1
			case "invalid JWT":
				input.RefreshToken = "invalid"
				want = domain.ErrInvalidToken
				wantReads, wantAccounts = 0, 0
			case "expired JWT":
				want = domain.ErrTokenExpired
				wantReads, wantAccounts = 0, 0
			case "access token":
				input.RefreshToken = previous.AccessToken
				want = domain.ErrInvalidToken
				wantReads, wantAccounts = 0, 0
			case "missing session":
				s.readErr = domain.ErrSessionNotFound
				want = s.readErr
				wantAccounts = 0
			case "expired session":
				s.session.ExpiresAt = now
				want = domain.ErrSessionExpired
				wantAccounts = 0
			case "foreign account":
				s.session.AccountID = uuid.New()
				want = domain.ErrSessionAccountMismatch
				wantAccounts = 0
			case "wrong CSRF":
				input.CSRFToken = "wrong"
				want = domain.ErrInvalidCSRFToken
				wantAccounts = 0
			case "missing CSRF":
				input.CSRFToken = ""
				want = domain.ErrInvalidCSRFToken
				wantAccounts = 0
			case "blocked":
				account.Status = accounts.StatusBlocked
				want = usecase.ErrAccountUnavailable
				wantRevoke = 1
			case "deleted":
				account.DeletedAt = &now
				want = usecase.ErrAccountUnavailable
				wantRevoke = 1
			case "anonymized":
				account.AnonymizedAt = &now
				want = usecase.ErrAccountUnavailable
				wantRevoke = 1
			case "missing account":
				a.readErr = accounts.ErrAccountNotFound
				want = usecase.ErrAccountUnavailable
				wantRevoke = 1
			case "PostgreSQL failure":
				a.readErr = failure
				want = failure
			case "JWT issue failure":
				tokens = failingTokens{TokenManager: manager, err: failure}
				want = failure
			case "Redis rotate failure":
				s.rotateErr = failure
				want = failure
				wantRotate, wantRevoke = 1, 1
			case "reuse":
				s.session.RefreshTokenHash = "a different stored hash"
				s.rotateErr = domain.ErrRefreshTokenReused
				want = s.rotateErr
				wantRotate = 1
			case "role changed":
				latest.Role = accounts.RoleCustomer
				want = usecase.ErrAccountUnavailable
				wantAccounts, wantRotate, wantRevoke = 2, 1, 1
			case "blocked after rotate":
				latest.Status = accounts.StatusBlocked
				want = usecase.ErrAccountUnavailable
				wantAccounts, wantRotate, wantRevoke = 2, 1, 1
			case "PostgreSQL failure after rotate":
				a.recheckErr = failure
				want = failure
				wantAccounts, wantRotate, wantRevoke = 2, 1, 1
			}
			deps, cfg := testutil.AuthFixture(t)
			deps.AccountStore, deps.Tokens, deps.Sessions = a, tokens, s
			r := mustAuth(t, deps, cfg)
			result, err := r.Refresh(t.Context(), input)
			if !errors.Is(err, want) || s.reads != wantReads || a.reads != wantAccounts || s.rotations != wantRotate || s.revoked != wantRevoke {
				t.Fatalf("got error %v and calls session=%d account=%d rotate=%d revoke=%d", err, s.reads, a.reads, s.rotations, s.revoked)
			}
			if want != nil {
				if result != nil {
					t.Fatal("tokens returned on error")
				}
				return
			}
			access, err := manager.ValidateAccessToken(result.AccessToken, time.Now())
			if err != nil || access.Role == nil || *access.Role != accounts.RoleAdmin {
				t.Fatal("incorrect role")
			}
			refresh, err := manager.ValidateRefreshToken(result.RefreshToken, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			oldClaims, err := manager.ValidateRefreshToken(previous.RefreshToken, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			change := s.change
			if refresh.SessionID != sid || *refresh.TokenID == *oldClaims.TokenID || change.SessionID != sid || change.AccountID != id ||
				change.CSRFToken != input.CSRFToken || !change.ExpiresAt.Equal(refresh.ExpiresAt) ||
				!change.RefreshedAt.Equal(refresh.IssuedAt) || change.CurrentHash != token.HashRefreshToken(input.RefreshToken) ||
				change.NewHash != token.HashRefreshToken(result.RefreshToken) {
				t.Fatal("incorrect rotation arguments")
			}
		})
	}
}
