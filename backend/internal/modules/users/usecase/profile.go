package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
)

func (u *UseCase) CreateProfile(ctx context.Context, accountID uuid.UUID) error {
	return u.profiles.CreateProfile(ctx, accountID)
}

func (u *UseCase) DeleteProfile(ctx context.Context, accountID uuid.UUID) error {
	return u.profiles.DeleteProfile(ctx, accountID)
}

func (u *UseCase) GetProfile(ctx context.Context, accountID uuid.UUID) (*domain.Profile, error) {
	if accountID == uuid.Nil {
		return nil, domain.ErrInvalidProfile
	}
	return u.profiles.GetByID(ctx, accountID)
}

func (update ProfileUpdate) Empty() bool {
	return !update.FirstName.Set && !update.LastName.Set && !update.MiddleName.Set && !update.Phone.Set && !update.Telegram.Set
}

func (f FieldUpdate) valueIfSet() *string {
	if !f.Set {
		return nil
	}
	return f.Value
}

func (u *UseCase) UpdateProfile(ctx context.Context, accountID uuid.UUID, authVersion int64, update ProfileUpdate) (*domain.Profile, error) {
	if accountID == uuid.Nil || update.Empty() {
		return nil, domain.ErrInvalidProfile
	}

	fields := domain.Profile{
		FirstName:  update.FirstName.valueIfSet(),
		LastName:   update.LastName.valueIfSet(),
		MiddleName: update.MiddleName.valueIfSet(),
		Phone:      update.Phone.valueIfSet(),
		Telegram:   update.Telegram.valueIfSet(),
	}
	normalized, err := fields.Normalized()
	if err != nil {
		return nil, err
	}

	update.FirstName.Value = normalized.FirstName
	update.LastName.Value = normalized.LastName
	update.MiddleName.Value = normalized.MiddleName
	update.Phone.Value = normalized.Phone
	update.Telegram.Value = normalized.Telegram
	var profile *domain.Profile
	err = u.tx.WithTx(ctx, func(txCtx context.Context) error {
		if err := u.accounts.AuthorizeProfileUpdate(txCtx, accountID, authVersion); err != nil {
			return err
		}
		updated, err := u.profiles.UpdateProfile(txCtx, accountID, update)
		profile = updated
		return err
	})
	if err != nil {
		return nil, err
	}
	return profile, nil
}
