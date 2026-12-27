package usecase

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type Accounts interface {
	EmailExists(context.Context, string) (bool, error)
	GetByEmail(context.Context, string) (*accounts.Account, error)
}

type OTPMailer interface {
	SendOTP(context.Context, string, domain.OTPPurpose, string) error
}

type OTPRepository interface {
	Create(context.Context, domain.OTPChallenge, time.Duration) error
	GetByID(context.Context, uuid.UUID) (*domain.OTPChallenge, error)
	VerifyAndConsume(context.Context, uuid.UUID, domain.Secret, int, *OTPDeletionBinding, netip.Addr) (*domain.OTPChallenge, error)
	Delete(context.Context, uuid.UUID) error
}

type OTPRateLimiter interface {
	Reserve(context.Context, string, netip.Addr, OTPRateLimits) (time.Duration, error)
}

type SessionsRepository interface {
	Create(context.Context, domain.Session) error
	GetByID(context.Context, uuid.UUID) (*domain.Session, error)
	Rotate(context.Context, SessionRotation) error
	Revoke(context.Context, uuid.UUID, uuid.UUID) error // session ID, account ID
	RevokeAuthenticated(ctx context.Context, sessionID, accountID uuid.UUID, refreshHash, csrfToken domain.Secret) error
	// RevokeAll performs one bounded physical cleanup batch. Account versions invalidate any remainder.
	RevokeAll(ctx context.Context, accountID uuid.UUID, throughVersion int64) error
}

type VerificationAccounts interface {
	EmailExists(context.Context, string) (bool, error)
	GetByID(context.Context, uuid.UUID) (*accounts.Account, error)
	Create(context.Context, string) (*accounts.Account, error)
}

type AccountSoftDeleter interface {
	SoftDelete(context.Context, uuid.UUID, time.Time, int64) error
}

type AccountRestorer interface {
	Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, authVersion int64) (*accounts.Account, error)
}

type ProfileCreator interface {
	CreateProfile(context.Context, uuid.UUID) error
}

type TransactionManager interface {
	WithTx(context.Context, func(context.Context) error) error
}

type TokenManager interface {
	IssueTokenPair(uuid.UUID, uuid.UUID, accounts.Role, time.Time) (*domain.TokenPair, error)
	ValidateAccessToken(domain.Secret, time.Time) (*domain.TokenClaims, error)
	ValidateRefreshToken(domain.Secret, time.Time) (*domain.TokenClaims, error)
}
