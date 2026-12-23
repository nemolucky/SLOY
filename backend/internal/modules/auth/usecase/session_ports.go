package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type SessionRotation struct {
	SessionID   uuid.UUID
	AccountID   uuid.UUID
	CurrentHash domain.Secret
	NewHash     domain.Secret
	CSRFToken   domain.Secret
	RefreshedAt time.Time
	ExpiresAt   time.Time
}

type SessionsRepository interface {
	Create(context.Context, domain.Session) error
	GetByID(context.Context, uuid.UUID) (domain.Session, error)
	Rotate(context.Context, SessionRotation) error
	Revoke(context.Context, uuid.UUID, uuid.UUID) error // session ID, account ID
	RevokeAll(context.Context, uuid.UUID) error         // account ID
}
