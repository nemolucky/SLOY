package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (u *UseCase) SoftDelete(ctx context.Context, accountID uuid.UUID, now time.Time, authVersion int64) error {
	_, err := u.accounts.SoftDelete(ctx, accountID, now, authVersion)
	return err
}
