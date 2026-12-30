package usecase_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type verifyFlow struct {
	challenge                                                                      *domain.OTPChallenge
	otpErr, errorAfterCreate, errorCreate, errorProfile, errorCommit, errorSession error
	account                                                                        *accounts.Account
	session                                                                        domain.Session
	created, profiled, revoked, reads                                              int
	occupied                                                                       bool
	txCtx                                                                          context.Context
}

type verifyOTPStub struct {
	usecase.OTPRepository
	flow *verifyFlow
}

func (s verifyOTPStub) VerifyAndConsume(_ context.Context, id uuid.UUID, hash domain.Secret, max int, binding *usecase.OTPDeletionBinding, _ netip.Addr) (*domain.OTPChallenge, error) {
	f := s.flow
	if id == uuid.Nil || hash != "fixture" || max != 5 || binding != nil {
		return nil, errors.New("bad verification parameters")
	}
	if f.otpErr != nil {
		return nil, f.otpErr
	}
	if f.challenge == nil {
		return nil, domain.ErrOTPChallengeNotFound
	}
	c := f.challenge
	f.challenge = nil
	return c, nil
}
func (f *verifyFlow) EmailExists(ctx context.Context, _ string) (bool, error) {
	if ctx != f.txCtx {
		return false, errors.New("missing transaction context")
	}
	return f.occupied, nil
}
func (f *verifyFlow) Create(ctx context.Context, _ string) (*accounts.Account, error) {
	if ctx != f.txCtx {
		return nil, errors.New("missing transaction context")
	}
	f.created++
	return f.account, f.errorCreate
}
func (f *verifyFlow) CreateProfile(ctx context.Context, id uuid.UUID) error {
	if ctx != f.txCtx || id != f.account.ID {
		return errors.New("bad profile context or ID")
	}
	f.profiled++
	return f.errorProfile
}
func (f *verifyFlow) WithTx(ctx context.Context, fn func(context.Context) error) error {
	txCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	f.txCtx = txCtx
	if err := fn(txCtx); err != nil {
		return err
	}
	return f.errorCommit
}
func (f *verifyFlow) GetByID(_ context.Context, _ uuid.UUID) (*accounts.Account, error) {
	f.reads++
	if f.session.ID != uuid.Nil && f.errorAfterCreate != nil {
		return nil, f.errorAfterCreate
	}
	return f.account, nil
}

type sessionStub struct {
	flow *verifyFlow
}

func (s sessionStub) Create(ctx context.Context, session domain.Session) error {
	if ctx == s.flow.txCtx {
		return errors.New("session creation inside transaction")
	}
	s.flow.session = session
	return s.flow.errorSession
}
func (s sessionStub) Revoke(_ context.Context, id, owner uuid.UUID) error {
	if id != s.flow.session.ID || owner != s.flow.session.AccountID {
		return errors.New("revoked unrelated session")
	}
	s.flow.revoked++
	return nil
}

func (sessionStub) GetByID(context.Context, uuid.UUID) (*domain.Session, error) {
	return nil, errors.New("Verify session stub: unexpected GetByID")
}

func (sessionStub) Rotate(context.Context, usecase.SessionRotation) error {
	return errors.New("Verify session stub: unexpected Rotate")
}

func (sessionStub) RevokeAuthenticated(context.Context, uuid.UUID, uuid.UUID, domain.Secret, domain.Secret) error {
	return errors.New("Verify session stub: unexpected RevokeAuthenticated")
}

func (sessionStub) RevokeAll(context.Context, uuid.UUID, int64) error {
	return errors.New("Verify session stub: unexpected RevokeAll")
}

type failingTokens struct {
	usecase.TokenManager
	err error
}

func (f failingTokens) IssueTokenPair(uuid.UUID, uuid.UUID, accounts.Role, time.Time) (*domain.TokenPair, error) {
	return nil, f.err
}

func TestVerify(t *testing.T) {
	email := "person@example.test"
	now := time.Now()
	failure := errors.New("service failed")
	for _, name := range []string{"login", "register", "missing", "invalid", "expired", "attempts", "rejected purpose", "redis failure",
		"blocked", "deleted", "anonymized", "email mismatch", "conflict", "create failure", "profile failure", "commit failure",
		"no profile provider", "JWT failure", "session failure", "account removed after session"} {
		t.Run(name, func(t *testing.T) {
			account := &accounts.Account{AuthVersion: 1, ID: uuid.New(), Email: &email, Role: accounts.RoleAdmin, Status: accounts.StatusActive}
			cid := uuid.New()
			f := &verifyFlow{account: account, challenge: &domain.OTPChallenge{ID: cid, Email: email, AccountID: &account.ID, AuthVersion: account.AuthVersion, Purpose: domain.OTPPurposeLogin}}
			manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
				base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", time.Minute, 24*time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			deps, cfg := testutil.AuthFixture(t)
			deps.AccountStore, deps.Profiles, deps.Transactions = f, f, f
			deps.Tokens, deps.Sessions = manager, sessionStub{flow: f}
			deps.Challenges = verifyOTPStub{flow: f}
			deps.HashOTP = func(uuid.UUID, string) domain.Secret { return "fixture" }
			var want error
			if name == "register" || name == "conflict" || name == "create failure" || name == "profile failure" || name == "commit failure" || name == "no profile provider" {
				f.challenge.Purpose = domain.OTPPurposeRegister
				account.Role = accounts.RoleCustomer
			}
			switch name {
			case "missing":
				f.otpErr = domain.ErrOTPChallengeNotFound
				want = domain.ErrInvalidOTP
			case "invalid":
				f.otpErr = domain.ErrInvalidOTP
				want = domain.ErrInvalidOTP
			case "expired":
				f.otpErr = domain.ErrOTPExpired
				want = domain.ErrInvalidOTP
			case "attempts":
				f.otpErr = domain.ErrOTPAttemptsExceeded
				want = domain.ErrInvalidOTP
			case "rejected purpose":
				f.challenge.Purpose = domain.OTPPurposeDelete
				want = domain.ErrInvalidOTP
			case "redis failure":
				f.otpErr = failure
				want = failure
			case "blocked":
				account.Status = accounts.StatusBlocked
				want = usecase.ErrAccountUnavailable
			case "deleted":
				account.DeletedAt = &now
				want = usecase.ErrAccountUnavailable
			case "anonymized":
				account.AnonymizedAt = &now
				want = usecase.ErrAccountUnavailable
			case "email mismatch":
				other := "other@example.test"
				account.Email = &other
				want = usecase.ErrAccountUnavailable
			case "conflict":
				f.occupied = true
				want = accounts.ErrAccountAlreadyExists
			case "create failure":
				f.errorCreate = failure
				want = failure
			case "profile failure":
				f.errorProfile = failure
				want = failure
			case "commit failure":
				f.errorCommit = failure
				want = failure
			case "no profile provider":
				deps.Profiles = nil
				want = usecase.ErrVerificationUnavailable
			case "JWT failure":
				deps.Tokens = failingTokens{err: failure}
				want = failure
			case "session failure":
				f.errorSession = failure
				want = failure
			case "account removed after session":
				f.errorAfterCreate = accounts.ErrAccountNotFound
				want = usecase.ErrAccountUnavailable
			}
			r, err := usecase.New(deps, cfg)
			if name == "no profile provider" {
				if !errors.Is(err, want) || r != nil || f.created != 0 || f.session.ID != uuid.Nil || f.revoked != 0 || f.challenge == nil {
					t.Fatalf("incomplete assembly had side effects or returned the wrong result: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			input := usecase.VerifyInput{ChallengeID: cid, Code: "012345"}
			output, err := r.Verify(t.Context(), input)
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
			if want != nil {
				if output != nil {
					t.Fatal("tokens returned on failure")
				}
				shouldRevoke := name == "session failure" || name == "account removed after session"
				if (f.revoked == 1) != shouldRevoke || (f.session.ID != uuid.Nil) != shouldRevoke {
					t.Fatal("incorrect session side effects")
				}
				return
			}
			csrf, err := base64.RawURLEncoding.DecodeString(string(output.CSRFToken))
			if err != nil || len(csrf) != 32 || output.CSRFToken != f.session.CSRFToken {
				t.Fatal("invalid CSRF")
			}
			claims, err := manager.ValidateRefreshToken(output.RefreshToken, time.Now())
			if err != nil || claims.SessionID != f.session.ID || claims.ExpiresAt != f.session.ExpiresAt || f.session.RefreshTokenHash != token.HashRefreshToken(output.RefreshToken) {
				t.Fatal("session differs from issued refresh")
			}
			access, err := manager.ValidateAccessToken(output.AccessToken, time.Now())
			if err != nil || access.Role == nil || *access.Role != account.Role {
				t.Fatal("incorrect current role")
			}
			if name == "login" && (f.created != 0 || f.profiled != 0 || f.reads != 2) {
				t.Fatal("incorrect login calls")
			}
			if name == "register" && (f.created != 1 || f.profiled != 1) {
				t.Fatal("account or profile was skipped")
			}
			output, err = r.Verify(t.Context(), input)
			if output != nil || !errors.Is(err, domain.ErrInvalidOTP) {
				t.Fatal("consumed OTP accepted twice")
			}
		})
	}
}
