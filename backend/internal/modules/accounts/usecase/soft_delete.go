package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (u *UseCase) SoftDelete(ctx context.Context, accountID uuid.UUID, now time.Time) error {
	_, err := u.accounts.SoftDelete(ctx, accountID, now)
	return err
}
