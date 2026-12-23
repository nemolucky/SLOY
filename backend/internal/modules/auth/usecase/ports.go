package usecase

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type AccountEmailLookup interface {
	EmailExists(context.Context, string) (bool, error)
}

type RegistrationMailer interface {
	SendRegistrationOTP(context.Context, string, string) error
}

type OTPRepository interface {
	Create(context.Context, domain.OTPChallenge, time.Duration) error
	GetByID(context.Context, uuid.UUID) (*domain.OTPChallenge, error)
	VerifyAndConsume(context.Context, uuid.UUID, domain.Secret, int, *OTPDeletionBinding) (*domain.OTPChallenge, error)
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
	RevokeAll(context.Context, uuid.UUID) error         // account ID
}
