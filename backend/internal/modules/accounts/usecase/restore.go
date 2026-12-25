package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

func (u *UseCase) Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, authVersion int64) (*domain.Account, error) {
	return u.accounts.Restore(ctx, id, now, cutoff, authVersion)
}
