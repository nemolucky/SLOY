package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) RequestRestore(ctx context.Context, input RequestRestoreInput) (*RegisterOutput, error) {
	grace := r.verification.DeletionGracePeriod
	if grace <= 0 || r.verification.Restoration == nil {
		return nil, ErrVerificationUnavailable
	}
	email, err := r.reserveOTP(ctx, input.Email, input.IP)
	if err != nil {
		return nil, err
	}
	account, err := r.accounts.GetByEmail(ctx, email)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return r.challengeResponse()
	}
	if err != nil {
		return nil, fmt.Errorf("restore: read account: %w", err)
	}
	if !canRestoreAccount(account, time.Now(), grace) {
		return r.challengeResponse()
	}
	return r.issueOTP(ctx, email, domain.OTPPurposeRestore, account, nil)
}

func (r *UseCase) verifyRestore(ctx context.Context, challenge *domain.OTPChallenge) (*accounts.Account, error) {
	if challenge.AccountID == nil || *challenge.AccountID == uuid.Nil || challenge.AuthVersion <= 0 {
		return nil, domain.ErrInvalidOTP
	}
	v := r.verification
	if v.Restoration == nil || v.DeletionGracePeriod <= 0 {
		return nil, ErrVerificationUnavailable
	}
	id := *challenge.AccountID
	account, err := v.Accounts.GetByID(ctx, id)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, accounts.ErrAccountStateConflict
	}
	if err != nil {
		return nil, fmt.Errorf("restore: read account: %w", err)
	}
	if !canRestoreAccount(account, time.Now(), v.DeletionGracePeriod) || account.ID != id ||
		account.AuthVersion != challenge.AuthVersion || *account.Email != challenge.Email {
		return nil, accounts.ErrAccountStateConflict
	}
	if err := v.Sessions.RevokeAll(ctx, id, account.AuthVersion); err != nil {
		return nil, fmt.Errorf("restore: revoke old sessions: %w", err)
	}
	now := time.Now().UTC()
	restored, err := v.Restoration.Restore(ctx, id, now, now.Add(-v.DeletionGracePeriod), challenge.AuthVersion)
	if err != nil {
		return nil, fmt.Errorf("restore: update account: %w", err)
	}
	return restored, nil
}

func canRestoreAccount(account *accounts.Account, now time.Time, grace time.Duration) bool {
	return account != nil && account.AuthVersion > 0 && account.Email != nil && *account.Email != "" &&
		account.IsActive() && account.CanRestore(now, grace)
}
