package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

var ErrRepositoryUnavailable = errors.New("accounts repository unavailable")

// Repository persists accounts. cutoff is the latest deletion timestamp
// eligible for anonymization: restore requires deleted_at > cutoff.
type Repository interface {
	Create(ctx context.Context, email string) (*domain.Account, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error)
	GetByEmail(ctx context.Context, email string) (*domain.Account, error)
	SoftDelete(ctx context.Context, id uuid.UUID, now time.Time, authVersion int64) (*domain.Account, error)
	Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, authVersion int64) (*domain.Account, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (*domain.Account, error)
	ListPendingAnonymization(ctx context.Context, cutoff time.Time, limit int, after *AnonymizationCandidate) ([]AnonymizationCandidate, error)
	Anonymize(ctx context.Context, id uuid.UUID, now, cutoff time.Time) (*domain.Account, error)
}
