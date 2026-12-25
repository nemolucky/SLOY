package usecase_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type restoreFunc func(context.Context, uuid.UUID, time.Time, time.Time, int64) (*accounts.Account, error)

func (f restoreFunc) Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, version int64) (*accounts.Account, error) {
	return f(ctx, id, now, cutoff, version)
}

type restoreSessions struct {
	sessionStub
	revokeAll func(uuid.UUID, int64) error
}

func (s restoreSessions) RevokeAll(_ context.Context, id uuid.UUID, version int64) error {
	return s.revokeAll(id, version)
}

func TestRequestRestore(t *testing.T) {
	const grace = 168 * time.Hour
	for _, name := range []string{"deleted", "active", "missing", "blocked", "anonymized", "boundary", "expired"} {
		t.Run(name, func(t *testing.T) {
			email := "owner@example.test"
			now := time.Now()
			deleted := now.Add(-time.Hour)
			a := &accounts.Account{ID: uuid.New(), Email: &email, AuthVersion: 2, DeletedAt: &deleted, Status: accounts.StatusActive}
			d := &registerDouble{account: a}
			switch name {
			case "active":
				a.DeletedAt = nil
			case "missing":
				d.lookupErr = accounts.ErrAccountNotFound
			case "blocked":
				a.Status = accounts.StatusBlocked
			case "anonymized":
				a.AnonymizedAt = &now
			case "boundary":
				deleted = now.Add(-grace)
			case "expired":
				deleted = now.Add(-grace - time.Hour)
			}
			u := usecase.New(d, d, d, d, func(int) (string, error) { return "012345", nil },
				func(uuid.UUID, string) domain.Secret { return "fixture" },
				usecase.RegisterConfig{OTPTTL: 5 * time.Minute, Limits: usecase.OTPRateLimits{Cooldown: time.Minute}},
				usecase.Verification{DeletionGracePeriod: grace, Restoration: restoreFunc(nil)})
			out, err := u.RequestRestore(t.Context(), usecase.RequestRestoreInput{Email: " OWNER@EXAMPLE.TEST ", IP: netip.MustParseAddr("192.0.2.1")})
			if err != nil || out == nil || out.ChallengeID == uuid.Nil || out.ExpiresIn != 300 || out.ResendAfter != 60 || d.email != email {
				t.Fatalf("unexpected challenge: %v", err)
			}
			if name == "deleted" {
				c := d.challenge
				if c.ID != out.ChallengeID || c.Purpose != domain.OTPPurposeRestore || c.AccountID == nil || *c.AccountID != a.ID ||
					c.SessionID != nil || c.AuthVersion != a.AuthVersion || d.sentCode != "012345" {
					t.Fatal("incorrect restore OTP")
				}
			} else if d.challenge.ID != uuid.Nil || d.sentCode != "" {
				t.Fatal("ineligible account received OTP")
			}
		})
	}
}

func TestVerifyRestore(t *testing.T) {
	const grace = 168 * time.Hour
	failure := errors.New("fixture failure")
	manager, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "test", "test-api", time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"success", "version mismatch", "expired after issuance", "revoke failure", "restore failure", "session failure"} {
		t.Run(name, func(t *testing.T) {
			email, deleted, id := "owner@example.test", time.Now().Add(-time.Hour), uuid.New()
			a := accounts.Account{ID: id, Email: &email, AuthVersion: 2, DeletedAt: &deleted, Status: accounts.StatusActive, Role: accounts.RoleCustomer}
			f := &verifyFlow{account: &a, challenge: &domain.OTPChallenge{ID: uuid.New(), Email: email, AuthVersion: a.AuthVersion, AccountID: &id, Purpose: domain.OTPPurposeRestore}}
			cid := f.challenge.ID
			revokeCalls, restoreCalls := 0, 0
			var want error
			switch name {
			case "version mismatch":
				f.challenge.AuthVersion--
				want = accounts.ErrAccountStateConflict
			case "expired after issuance":
				deleted = time.Now().Add(-grace)
				want = accounts.ErrAccountStateConflict
			case "revoke failure", "restore failure", "session failure":
				want = failure
			}
			if name == "session failure" {
				f.errorSession = failure
			}
			s := restoreSessions{sessionStub: sessionStub{flow: f}, revokeAll: func(gotID uuid.UUID, version int64) error {
				revokeCalls++
				if gotID != id || version != 2 {
					t.Fatal("wrong revocation target")
				}
				if name == "revoke failure" {
					return failure
				}
				return nil
			}}
			repository := restoreFunc(func(_ context.Context, gotID uuid.UUID, now, cutoff time.Time, version int64) (*accounts.Account, error) {
				restoreCalls++
				if revokeCalls != 1 || gotID != id || version != 2 || now.Sub(cutoff) != grace {
					t.Fatal("wrong restore ordering or inputs")
				}
				if name == "restore failure" {
					return nil, failure
				}
				updated := a
				updated.DeletedAt, updated.AuthVersion = nil, 3
				f.account = &updated
				return &updated, nil
			})
			u := usecase.New(nil, nil, verifyOTPStub{flow: f}, nil, nil, func(uuid.UUID, string) domain.Secret { return "fixture" },
				usecase.RegisterConfig{}, usecase.Verification{Accounts: f, Restoration: repository, DeletionGracePeriod: grace, Sessions: s, Tokens: manager, MaxAttempts: 5})
			input := usecase.VerifyInput{ChallengeID: cid, Code: "012345"}
			got, err := u.Verify(t.Context(), input)
			if !errors.Is(err, want) || (got != nil) != (want == nil) {
				t.Fatalf("unexpected Verify result: %v", err)
			}
			restored := name == "success" || name == "session failure"
			if (f.account.DeletedAt == nil) != restored || (f.session.ID != uuid.Nil) != restored ||
				(restoreCalls == 1) != (restored || name == "restore failure") || f.profiled != 0 || f.created != 0 {
				t.Fatal("incorrect partial failure behavior")
			}
			if got != nil && (got.Account.ID != id || got.Account.AuthVersion != 3 || f.session.AuthVersion != 3) {
				t.Fatal("incorrect restored account or session")
			}
			if _, err := u.Verify(t.Context(), input); !errors.Is(err, domain.ErrInvalidOTP) {
				t.Fatalf("restore OTP replay: %v", err)
			}
		})
	}
}
