package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

func (u *UseCase) Me(ctx context.Context, accountID uuid.UUID) (*domain.Account, error) {
	account, err := u.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	switch {
	case account == nil:
		return nil, domain.ErrAccountNotFound
	case account.IsAnonymized():
		return nil, domain.ErrAccountAnonymized
	case account.IsDeleted():
		return nil, domain.ErrAccountDeleted
	case account.IsBlocked():
		return nil, domain.ErrAccountBlocked
	case !account.IsActive() || account.Email == nil || *account.Email == "":
		return nil, domain.ErrAccountStateConflict
	default:
		return account, nil
	}
}
