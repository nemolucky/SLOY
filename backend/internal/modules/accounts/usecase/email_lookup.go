package usecase

import (
	"context"
	"errors"
	"github.com/google/uuid"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

// EmailExists expects a canonical email and includes blocked and soft-deleted accounts.
func (l *UseCase) EmailExists(ctx context.Context, email string) (bool, error) {
	_, err := l.GetByEmail(ctx, email)
	if errors.Is(err, domain.ErrAccountNotFound) {
		return false, nil
	}
	return err == nil, err
}

// GetByEmail returns the account regardless of lifecycle state.
func (l *UseCase) GetByEmail(ctx context.Context, email string) (*domain.Account, error) {
	return l.accounts.GetByEmail(ctx, email)
}

func (l *UseCase) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return l.accounts.GetByID(ctx, id)
}

func (l *UseCase) Create(ctx context.Context, email string) (*domain.Account, error) {
	return l.accounts.Create(ctx, email)
}
