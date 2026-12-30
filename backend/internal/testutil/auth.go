package testutil

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/otp"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

// AuthFixture gives scenario tests a complete assembly. Replace the ports the
// scenario uses; a call to a default storage or delivery port fails the test.
func AuthFixture(t *testing.T) (usecase.Dependencies, usecase.Config) {
	t.Helper()
	key := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	tokens, err := token.NewManager(key(1), key(2), "test", "test-api", time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	hasher, err := otp.NewHasher(key(3))
	if err != nil {
		t.Fatal(err)
	}
	ports := unusedAuthPorts{t}
	return usecase.Dependencies{
			AccountLookup: ports, AccountStore: ports, Deletion: ports, Restoration: ports,
			Profiles: ports, Transactions: ports, Challenges: unusedChallenges{ports},
			Limiter: ports, Mailer: ports, GenerateOTP: otp.Generate, HashOTP: hasher.Hash,
			Tokens: tokens, Sessions: unusedSessions{ports},
		}, usecase.Config{
			OTPLength: domain.OTPLength, OTPTTL: 5 * time.Minute, OTPMaxAttempts: 5,
			OTPLimits:           usecase.OTPRateLimits{Cooldown: time.Minute, EmailPerHour: 5},
			DeletionGracePeriod: 7 * 24 * time.Hour,
		}
}

type unusedAuthPorts struct{ t *testing.T }
type unusedChallenges struct{ unusedAuthPorts }
type unusedSessions struct{ unusedAuthPorts }

func (p unusedAuthPorts) unexpected(operation string) {
	p.t.Helper()
	p.t.Fatalf("unexpected Auth fixture call to %s", operation)
}

func (p unusedAuthPorts) EmailExists(context.Context, string) (bool, error) {
	p.unexpected("AuthPorts.EmailExists")
	return false, nil
}

func (p unusedAuthPorts) GetByEmail(context.Context, string) (*accounts.Account, error) {
	p.unexpected("AuthPorts.GetByEmail")
	return nil, nil
}

func (p unusedAuthPorts) GetByID(context.Context, uuid.UUID) (*accounts.Account, error) {
	p.unexpected("AuthPorts.GetByID")
	return nil, nil
}

func (p unusedAuthPorts) Create(context.Context, string) (*accounts.Account, error) {
	p.unexpected("AuthPorts.Create")
	return nil, nil
}

func (p unusedAuthPorts) SoftDelete(context.Context, uuid.UUID, time.Time, int64) error {
	p.unexpected("AuthPorts.SoftDelete")
	return nil
}

func (p unusedAuthPorts) Restore(context.Context, uuid.UUID, time.Time, time.Time, int64) (*accounts.Account, error) {
	p.unexpected("AuthPorts.Restore")
	return nil, nil
}

func (p unusedAuthPorts) CreateProfile(context.Context, uuid.UUID) error {
	p.unexpected("AuthPorts.CreateProfile")
	return nil
}

func (p unusedAuthPorts) WithTx(context.Context, func(context.Context) error) error {
	p.unexpected("AuthPorts.WithTx")
	return nil
}

func (p unusedAuthPorts) SendOTP(context.Context, string, domain.OTPPurpose, string) error {
	p.unexpected("AuthPorts.SendOTP")
	return nil
}

func (p unusedAuthPorts) Reserve(context.Context, string, netip.Addr, usecase.OTPRateLimits) (time.Duration, error) {
	p.unexpected("AuthPorts.Reserve")
	return 0, nil
}

func (p unusedChallenges) Create(context.Context, domain.OTPChallenge, time.Duration) error {
	p.unexpected("Challenges.Create")
	return nil
}

func (p unusedChallenges) VerifyAndConsume(context.Context, uuid.UUID, domain.Secret, int, *usecase.OTPDeletionBinding, netip.Addr) (*domain.OTPChallenge, error) {
	p.unexpected("Challenges.VerifyAndConsume")
	return nil, nil
}

func (p unusedChallenges) Delete(context.Context, uuid.UUID) error {
	p.unexpected("Challenges.Delete")
	return nil
}

func (p unusedSessions) Create(context.Context, domain.Session) error {
	p.unexpected("Sessions.Create")
	return nil
}

func (p unusedSessions) GetByID(context.Context, uuid.UUID) (*domain.Session, error) {
	p.unexpected("Sessions.GetByID")
	return nil, nil
}

func (p unusedSessions) Rotate(context.Context, usecase.SessionRotation) error {
	p.unexpected("Sessions.Rotate")
	return nil
}

func (p unusedSessions) Revoke(context.Context, uuid.UUID, uuid.UUID) error {
	p.unexpected("Sessions.Revoke")
	return nil
}

func (p unusedSessions) RevokeAuthenticated(context.Context, uuid.UUID, uuid.UUID, domain.Secret, domain.Secret) error {
	p.unexpected("Sessions.RevokeAuthenticated")
	return nil
}

func (p unusedSessions) RevokeAll(context.Context, uuid.UUID, int64) error {
	p.unexpected("Sessions.RevokeAll")
	return nil
}
