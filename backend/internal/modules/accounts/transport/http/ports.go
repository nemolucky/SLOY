package httpapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type UseCase interface {
	Me(context.Context, uuid.UUID) (*domain.Account, error)
}

type AuthUseCase interface {
	RequestDelete(context.Context, auth.RequestDeleteInput) (*auth.RegisterOutput, error)
	ConfirmDelete(context.Context, auth.ConfirmDeleteInput) error
	RequestRestore(context.Context, auth.RequestRestoreInput) (*auth.RegisterOutput, error)
}
