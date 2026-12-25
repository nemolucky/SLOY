package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

var ErrDeleteVerificationUnavailable = errors.New("auth: delete verification unavailable")

func (r *UseCase) ConfirmDelete(ctx context.Context, input ConfirmDeleteInput) error {
	if !validOTPInput(input.ChallengeID, input.Code) {
		return ErrInvalidVerificationInput
	}
	if input.AccountID == uuid.Nil || input.SessionID == uuid.Nil {
		return domain.ErrSessionNotFound
	}
	v := r.verification
	if v.Deletion == nil || v.MaxAttempts <= 0 {
		return ErrVerificationUnavailable
	}
	account, err := r.accountForDeletion(ctx, input.AccountID)
	if err != nil {
		return err
	}
	session, err := r.sessionForAccount(ctx, input.AccountID, input.SessionID)
	switch {
	case errors.Is(err, domain.ErrSessionNotFound), errors.Is(err, domain.ErrSessionExpired), errors.Is(err, domain.ErrSessionAccountMismatch):
		return err
	case err != nil:
		return fmt.Errorf("%w: %w", ErrDeleteVerificationUnavailable, err)
	}

	if !session.MatchesAuthVersion(account.AuthVersion) {
		return domain.ErrSessionNotFound
	}
	challenge, err := r.challenges.VerifyAndConsume(ctx, input.ChallengeID, r.hash(input.ChallengeID, input.Code),
		v.MaxAttempts, &OTPDeletionBinding{AuthVersion: account.AuthVersion, AccountID: input.AccountID, SessionID: input.SessionID}, input.IP)
	switch {
	case invalidOTP(err):
		return domain.ErrInvalidOTP
	case err != nil:
		return fmt.Errorf("%w: consume OTP: %w", ErrDeleteVerificationUnavailable, err)
	case challenge == nil:
		return domain.ErrInvalidOTP
	}

	if err := v.Deletion.SoftDelete(ctx, input.AccountID, time.Now().UTC(), account.AuthVersion); err != nil {
		return fmt.Errorf("confirm delete: soft delete: %w", err)
	}

	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := v.Sessions.RevokeAll(cleanup, input.AccountID, account.AuthVersion); err != nil {
		slog.ErrorContext(cleanup, "revoke sessions after account deletion", "account_id", input.AccountID, "error", err)
	}
	return nil
}
