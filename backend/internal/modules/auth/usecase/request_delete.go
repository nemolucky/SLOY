package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) RequestDelete(ctx context.Context, input RequestDeleteInput) (*RegisterOutput, error) {
	if input.AccountID == uuid.Nil || input.SessionID == uuid.Nil {
		return nil, domain.ErrSessionNotFound
	}
	account, err := r.accountForDeletion(ctx, input.AccountID)
	if err != nil {
		return nil, err
	}
	if account.Email == nil || *account.Email == "" {
		return nil, accounts.ErrAccountStateConflict
	}

	session, err := r.sessionForAccount(ctx, input.AccountID, input.SessionID)
	switch {
	case errors.Is(err, domain.ErrSessionNotFound), errors.Is(err, domain.ErrSessionExpired), errors.Is(err, domain.ErrSessionAccountMismatch):
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrOTPDeliveryUnavailable, err)
	}
	if !session.MatchesAuthVersion(account.AuthVersion) {
		return nil, domain.ErrSessionNotFound
	}
	email, err := r.reserveOTP(ctx, *account.Email, input.IP)
	if err != nil {
		return nil, err
	}
	return r.issueOTP(ctx, email, domain.OTPPurposeDelete, account, &input.SessionID)
}

func (r *UseCase) accountForDeletion(ctx context.Context, id uuid.UUID) (*accounts.Account, error) {
	if r.verification.Accounts == nil {
		return nil, ErrVerificationUnavailable
	}
	account, err := r.verification.Accounts.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("auth: read account: %w", err)
	}
	switch {
	case account == nil || account.ID != id:
		return nil, accounts.ErrAccountNotFound
	case account.IsAnonymized():
		return nil, accounts.ErrAccountAnonymized
	case account.IsDeleted():
		return nil, accounts.ErrAccountDeleted
	case account.IsBlocked():
		return nil, accounts.ErrAccountBlocked
	case !account.CanAuthenticate():
		return nil, ErrAccountUnavailable

	}

	return account, nil
}
