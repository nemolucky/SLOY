package usecase

import (
	"context"
	"errors"
	"fmt"

	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) Login(ctx context.Context, input LoginInput) (*LoginOutput, error) {
	email, err := r.reserveOTP(ctx, input.Email, input.IP)
	if err != nil {
		return nil, err
	}

	account, err := r.deps.AccountLookup.GetByEmail(ctx, email)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return r.challengeResponse()
	}
	if err != nil {
		return nil, fmt.Errorf("login: look up account: %w", err)
	}
	if account == nil || !account.CanAuthenticate() {
		return r.challengeResponse()
	}

	// Verify must look up the bound account and check its state again.
	return r.issueOTP(ctx, email, domain.OTPPurposeLogin, account, nil)
}
