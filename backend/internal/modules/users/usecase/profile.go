package usecase

import (
	"context"

	"github.com/google/uuid"
)

func NewProfiles(repo ProfileRepository) *UseCase {
	return &UseCase{profiles: repo}
}

func (u *UseCase) CreateProfile(ctx context.Context, accountID uuid.UUID) error {
	return u.profiles.CreateProfile(ctx, accountID)
}
