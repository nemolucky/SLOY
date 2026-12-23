package usecase

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type OTPDeletionBinding struct {
	AccountID uuid.UUID
	SessionID uuid.UUID
}

type OTPRepository interface {
	Create(context.Context, domain.OTPChallenge, time.Duration) error
	GetByID(context.Context, uuid.UUID) (domain.OTPChallenge, error)
	VerifyAndConsume(context.Context, uuid.UUID, domain.Secret, int, *OTPDeletionBinding) (domain.OTPChallenge, error)
	Delete(context.Context, uuid.UUID) error
}

type OTPRateLimits struct {
	Cooldown     time.Duration
	EmailPerHour int
	IPMax        int
	IPWindow     time.Duration
}

type OTPRateLimiter interface {
	Reserve(context.Context, string, netip.Addr, OTPRateLimits) (time.Duration, error)
}
