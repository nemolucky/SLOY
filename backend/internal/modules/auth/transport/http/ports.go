package httpapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type UseCase interface {
	Register(context.Context, usecase.RegisterInput) (*usecase.RegisterOutput, error)
	Login(context.Context, usecase.LoginInput) (*usecase.LoginOutput, error)
	Verify(context.Context, usecase.VerifyInput) (*usecase.VerifyOutput, error)
	Refresh(context.Context, usecase.RefreshInput) (*domain.TokenPair, error)
	Logout(context.Context, usecase.LogoutInput) error
	GetCSRFToken(context.Context, domain.Secret, domain.Secret) (domain.Secret, error)
}

type Authenticator interface {
	Authenticate(context.Context, domain.Secret) (*domain.Principal, error)
}

type CSRFValidator interface {
	ValidateCSRF(context.Context, uuid.UUID, uuid.UUID, domain.Secret) error
}
