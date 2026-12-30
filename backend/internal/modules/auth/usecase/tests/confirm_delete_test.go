package usecase_test

import (
	"context"
	"errors"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type confirmStore struct {
	refreshSessions
	calls                        []string
	otpErr, deleteErr, revokeErr error
	binding                      usecase.OTPDeletionBinding
	deleted                      bool
}

type confirmOTP struct {
	usecase.OTPRepository
	store *confirmStore
}

func (otp confirmOTP) VerifyAndConsume(_ context.Context, id uuid.UUID, hash domain.Secret, max int, binding *usecase.OTPDeletionBinding, _ netip.Addr) (*domain.OTPChallenge, error) {
	s := otp.store
	s.calls = append(s.calls, "consume")
	if binding == nil || hash != "fixture" || max != 5 {
		return nil, errors.New("wrong OTP parameters")
	}
	s.binding = *binding
	if s.otpErr != nil {
		return nil, s.otpErr
	}
	s.otpErr = domain.ErrOTPChallengeNotFound
	return &domain.OTPChallenge{ID: id, Purpose: domain.OTPPurposeDelete}, nil
}

func (s *confirmStore) SoftDelete(_ context.Context, id uuid.UUID, at time.Time, version int64) error {
	s.calls = append(s.calls, "delete")
	if id != s.binding.AccountID || version != s.binding.AuthVersion || at.IsZero() {
		return errors.New("wrong delete parameters")
	}
	s.deleted = s.deleteErr == nil
	return s.deleteErr
}

func (s *confirmStore) RevokeAll(ctx context.Context, owner uuid.UUID, throughVersion int64) error {
	s.calls = append(s.calls, "revoke")
	if !s.deleted || owner != s.binding.AccountID || throughVersion != s.binding.AuthVersion {
		return errors.New("revoked before deletion")
	}
	return s.revokeErr
}

func TestConfirmDelete(t *testing.T) {
	failure := errors.New("dependency failure")
	for _, tc := range []struct {
		name  string
		want  error
		calls []string
	}{
		{"success", nil, []string{"consume", "delete", "revoke"}},
		{"wrong OTP", domain.ErrInvalidOTP, []string{"consume"}},
		{"expired OTP", domain.ErrInvalidOTP, []string{"consume"}},
		{"attempt limit", domain.ErrInvalidOTP, []string{"consume"}},
		{"wrong purpose", domain.ErrInvalidOTP, []string{"consume"}},
		{"wrong account binding", domain.ErrInvalidOTP, []string{"consume"}},
		{"wrong session binding", domain.ErrInvalidOTP, []string{"consume"}},
		{"missing account", accounts.ErrAccountNotFound, nil},
		{"blocked", accounts.ErrAccountBlocked, nil},
		{"missing session", domain.ErrSessionNotFound, nil},
		{"bad format", usecase.ErrInvalidVerificationInput, nil},
		{"PostgreSQL failure", failure, []string{"consume", "delete"}},
		{"Redis verification failure", failure, []string{"consume"}},
		{"Redis revocation failure", nil, []string{"consume", "delete", "revoke"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, sid := uuid.New(), uuid.New()
			a := &refreshAccounts{current: &accounts.Account{AuthVersion: 1, ID: id, Status: accounts.StatusActive}}
			s := &confirmStore{refreshSessions: refreshSessions{session: &domain.Session{AuthVersion: 1, ID: sid, AccountID: id, ExpiresAt: time.Now().Add(time.Hour)}}}
			input := usecase.ConfirmDeleteInput{AccountID: id, SessionID: sid, ChallengeID: uuid.New(), Code: "012345"}
			switch tc.name {
			case "wrong OTP":
				s.otpErr = domain.ErrInvalidOTP
			case "expired OTP":
				s.otpErr = domain.ErrOTPExpired
			case "attempt limit":
				s.otpErr = domain.ErrOTPAttemptsExceeded
			case "wrong purpose":
				s.otpErr = domain.ErrOTPPurposeMismatch
			case "wrong account binding", "wrong session binding":
				s.otpErr = domain.ErrOTPBindingMismatch
			case "missing account":
				a.readErr = accounts.ErrAccountNotFound
			case "blocked":
				a.current.Status = accounts.StatusBlocked
			case "missing session":
				s.readErr = domain.ErrSessionNotFound
			case "bad format":
				input.Code = "ABCDE0"
			case "PostgreSQL failure":
				s.deleteErr = failure
			case "Redis verification failure":
				s.otpErr = failure
			case "Redis revocation failure":
				s.revokeErr = failure
			}
			deps, cfg := testutil.AuthFixture(t)
			deps.AccountStore, deps.Sessions, deps.Deletion = a, s, s
			deps.Challenges = confirmOTP{store: s}
			deps.HashOTP = func(uuid.UUID, string) domain.Secret { return "fixture" }
			u := mustAuth(t, deps, cfg)
			err := u.ConfirmDelete(t.Context(), input)
			if !errors.Is(err, tc.want) || !slices.Equal(s.calls, tc.calls) || s.deleted != (tc.want == nil) {
				t.Fatalf("unexpected result: %v, calls %v, deleted %t", err, s.calls, s.deleted)
			}
			if len(tc.calls) > 0 && (s.binding.AccountID != id || s.binding.SessionID != sid) {
				t.Fatal("incorrect OTP binding")
			}
			if tc.name == "PostgreSQL failure" {
				a.reads = 0
				if err := u.ConfirmDelete(t.Context(), input); !errors.Is(err, domain.ErrInvalidOTP) {
					t.Fatalf("consumed OTP replay returned %v", err)
				}
			}
		})
	}
}
