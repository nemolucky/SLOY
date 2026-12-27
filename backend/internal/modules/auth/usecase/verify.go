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
	v := r.verification
	if v.Accounts == nil || v.Tokens == nil || v.Sessions == nil || v.MaxAttempts <= 0 {
		return nil, ErrVerificationUnavailable
	}
	hash := r.hash(input.ChallengeID, input.Code)
	challenge, err := r.challenges.VerifyAndConsume(ctx, input.ChallengeID, hash, v.MaxAttempts, nil, input.IP)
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
		if challenge.AccountID == nil || *challenge.AccountID == uuid.Nil || challenge.AuthVersion <= 0 {
			return nil, domain.ErrInvalidOTP
		}
		account, err = r.authenticatableAccount(ctx, *challenge.AccountID, challenge.Email)
		if err == nil && account.AuthVersion != challenge.AuthVersion {
			return nil, domain.ErrInvalidOTP
		}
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

func (r *UseCase) verifyRegistration(ctx context.Context, email string) (*accounts.Account, error) {
	v := r.verification
	if v.Profiles == nil || v.Transactions == nil {
		return nil, ErrVerificationUnavailable
	}
	var account *accounts.Account
	err := v.Transactions.WithTx(ctx, func(txCtx context.Context) error {
		occupied, err := v.Accounts.EmailExists(txCtx, email)
		if err != nil {
			return err
		}
		if occupied {
			return accounts.ErrAccountAlreadyExists
		}
		account, err = v.Accounts.Create(txCtx, email)
		if err != nil {
			return err
		}
		if account == nil || account.ID == uuid.Nil || !account.CanAuthenticate() || account.Role != accounts.RoleCustomer {
			return ErrAccountUnavailable
		}
		return v.Profiles.CreateProfile(txCtx, account.ID)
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
	account, err := r.verification.Accounts.GetByID(ctx, id)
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
