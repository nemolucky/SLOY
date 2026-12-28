package usecase

import (
	"context"

	"github.com/google/uuid"
)

func (u *UseCase) CreateProfile(ctx context.Context, accountID uuid.UUID) error {
	return u.profiles.CreateProfile(ctx, accountID)
}

func (u *UseCase) DeleteProfile(ctx context.Context, accountID uuid.UUID) error {
	return u.profiles.DeleteProfile(ctx, accountID)
}
