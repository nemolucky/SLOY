package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

// AuthorizeProfileUpdate locks the account until the caller's profile transaction completes.
func (u *UseCase) AuthorizeProfileUpdate(ctx context.Context, id uuid.UUID, authVersion int64) error {
	account, err := u.accounts.GetForUpdate(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case account == nil:
		return domain.ErrAccountNotFound
	case account.IsAnonymized():
		return domain.ErrAccountAnonymized
	case account.IsDeleted():
		return domain.ErrAccountDeleted
	case account.IsBlocked():
		return domain.ErrAccountBlocked
	case !account.CanAuthenticate() || authVersion <= 0 || account.AuthVersion != authVersion:
		return domain.ErrAccountStateConflict
	}
	return nil
}
