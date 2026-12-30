package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) Verify(ctx context.Context, input VerifyInput) (*VerifyOutput, error) {
	if !validOTPInput(input.ChallengeID, input.Code) {
		return nil, ErrInvalidVerificationInput
	}
	hash := r.deps.HashOTP(input.ChallengeID, input.Code)
	challenge, err := r.deps.Challenges.VerifyAndConsume(ctx, input.ChallengeID, hash, r.config.OTPMaxAttempts, nil, input.IP)
	if invalidOTP(err) {
		return nil, domain.ErrInvalidOTP
	}
	if err != nil {
		return nil, fmt.Errorf("verify: consume OTP: %w", err)
	}
	if challenge == nil {
		return nil, domain.ErrInvalidOTP
	}

	var account *accounts.Account
	switch challenge.Purpose {
	case domain.OTPPurposeRegister:
		account, err = r.verifyRegistration(ctx, challenge.Email)
	case domain.OTPPurposeLogin:
		account, err = r.verifyLogin(ctx, challenge)
	case domain.OTPPurposeRestore:
		account, err = r.verifyRestore(ctx, challenge)
	default:
		return nil, domain.ErrInvalidOTP
	}
	if err != nil {
		return nil, err
	}
	return r.createSession(ctx, account, challenge.Email)
}

func (r *UseCase) verifyLogin(ctx context.Context, challenge *domain.OTPChallenge) (*accounts.Account, error) {
	if challenge.AccountID == nil || *challenge.AccountID == uuid.Nil || challenge.AuthVersion <= 0 {
		return nil, domain.ErrInvalidOTP
	}
	account, err := r.authenticatableAccount(ctx, *challenge.AccountID, challenge.Email)
	if err != nil {
		return nil, err
	}
	if account.AuthVersion != challenge.AuthVersion {
		return nil, domain.ErrInvalidOTP
	}
	return account, nil
}

func (r *UseCase) verifyRegistration(ctx context.Context, email string) (*accounts.Account, error) {
	var account *accounts.Account
	err := r.deps.Transactions.WithTx(ctx, func(txCtx context.Context) error {
		occupied, err := r.deps.AccountStore.EmailExists(txCtx, email)
		if err != nil {
			return err
		}
		if occupied {
			return accounts.ErrAccountAlreadyExists
		}
		account, err = r.deps.AccountStore.Create(txCtx, email)
		if err != nil {
			return err
		}
		if account == nil || account.ID == uuid.Nil || !account.CanAuthenticate() || account.Role != accounts.RoleCustomer {
			return ErrAccountUnavailable
		}
		return r.deps.Profiles.CreateProfile(txCtx, account.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("verify: create account and profile: %w", err)
	}
	return account, nil
}

func (r *UseCase) authenticatableAccount(ctx context.Context, id uuid.UUID, email string) (*accounts.Account, error) {
	account, err := r.activeAccount(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("verify: read account: %w", err)
	}
	if *account.Email != email {
		return nil, ErrAccountUnavailable
	}
	return account, nil
}

func (r *UseCase) activeAccount(ctx context.Context, id uuid.UUID) (*accounts.Account, error) {
	account, err := r.deps.AccountStore.GetByID(ctx, id)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, ErrAccountUnavailable
	}
	if err != nil {
		return nil, err
	}
	if account == nil || account.ID != id || account.Email == nil || !account.CanAuthenticate() {
		return nil, ErrAccountUnavailable
	}
	return account, nil
}

func validOTPInput(id uuid.UUID, code string) bool {
	if id == uuid.Nil || len(code) != domain.OTPLength {
		return false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func invalidOTP(err error) bool {
	return errors.Is(err, domain.ErrOTPChallengeNotFound) || errors.Is(err, domain.ErrInvalidOTP) ||
		errors.Is(err, domain.ErrOTPExpired) || errors.Is(err, domain.ErrOTPAttemptsExceeded) ||
		errors.Is(err, domain.ErrOTPPurposeMismatch) || errors.Is(err, domain.ErrOTPBindingMismatch)
}
