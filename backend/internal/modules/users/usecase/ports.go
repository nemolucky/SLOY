package usecase

import (
	"context"

	"github.com/google/uuid"
)

type ProfileRepository interface {
	CreateProfile(context.Context, uuid.UUID) error
	DeleteProfile(context.Context, uuid.UUID) error
}
