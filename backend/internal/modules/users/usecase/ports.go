package usecase

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
)

// FieldUpdate leaves a field unchanged unless Set is true. A nil Value then clears it.
type FieldUpdate struct {
	Set   bool
	Value *string
}

type ProfileUpdate struct {
	FirstName  FieldUpdate
	LastName   FieldUpdate
	MiddleName FieldUpdate
	Phone      FieldUpdate
	Telegram   FieldUpdate
}

type AccountGuard interface {
	AuthorizeProfileUpdate(context.Context, uuid.UUID, int64) error
}

type TransactionManager interface {
	WithTx(context.Context, func(context.Context) error) error
}

type ProfileRepository interface {
	GetByID(context.Context, uuid.UUID) (*domain.Profile, error)
	UpdateProfile(context.Context, uuid.UUID, ProfileUpdate) (*domain.Profile, error)
	CreateProfile(context.Context, uuid.UUID) error
	DeleteProfile(context.Context, uuid.UUID) error
}

var ErrRepositoryUnavailable = errors.New("users repository unavailable")
