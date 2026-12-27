package usecase

import (
	"net/netip"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type RegisterInput struct {
	Email string
	IP    netip.Addr
}

type RegisterOutput struct {
	ChallengeID uuid.UUID
	ExpiresIn   int64
	ResendAfter int64
}

type LoginInput = RegisterInput
type LoginOutput = RegisterOutput
type RequestRestoreInput = RegisterInput

type RequestDeleteInput struct {
	AccountID uuid.UUID
	SessionID uuid.UUID
	IP        netip.Addr
}

type ConfirmDeleteInput struct {
	IP          netip.Addr
	AccountID   uuid.UUID
	SessionID   uuid.UUID
	ChallengeID uuid.UUID
	Code        string
}

type OTPDeletionBinding struct {
	AuthVersion int64
	AccountID   uuid.UUID
	SessionID   uuid.UUID
}

type OTPRateLimits struct {
	GlobalMax    int
	GlobalWindow time.Duration
	Cooldown     time.Duration
	EmailPerHour int
	IPMax        int
	IPWindow     time.Duration
}

type VerificationRateLimits struct {
	GlobalMax    int
	GlobalWindow time.Duration
	IPMax        int
	IPWindow     time.Duration
	EmailMax     int
	EmailWindow  time.Duration
}

type SessionRotation struct {
	AuthVersion int64
	SessionID   uuid.UUID
	AccountID   uuid.UUID
	CurrentHash domain.Secret
	NewHash     domain.Secret
	CSRFToken   domain.Secret
	RefreshedAt time.Time
	ExpiresAt   time.Time
}

type VerifyInput struct {
	IP          netip.Addr
	ChallengeID uuid.UUID
	Code        string
}

type VerifyOutput struct {
	Account *accounts.Account
	domain.TokenPair
	CSRFToken domain.Secret
}

type RefreshInput struct {
	RefreshToken domain.Secret
	CSRFToken    domain.Secret
}

type LogoutInput struct {
	RefreshToken domain.Secret
	CSRFToken    domain.Secret
}
