package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

type AnonymizationCandidate struct {
	ID        uuid.UUID
	DeletedAt time.Time
}

type TransactionManager interface {
	WithTx(context.Context, func(context.Context) error) error
}

type ProfileDeleter interface {
	DeleteProfile(context.Context, uuid.UUID) error
}

type SessionRevoker interface {
	RevokeAccountSessions(context.Context, uuid.UUID, int64) error
}

type Anonymizer struct {
	accounts Repository
	tx       TransactionManager
	profiles ProfileDeleter
	sessions SessionRevoker
	grace    time.Duration
}

func (u *UseCase) NewAnonymizer(tx TransactionManager, profiles ProfileDeleter, sessions SessionRevoker, grace time.Duration) *Anonymizer {
	return &Anonymizer{accounts: u.accounts, tx: tx, profiles: profiles, sessions: sessions, grace: grace}
}

func (u *Anonymizer) ListPending(ctx context.Context, now time.Time, limit int, after *AnonymizationCandidate) ([]AnonymizationCandidate, error) {
	return u.accounts.ListPendingAnonymization(ctx, now.Add(-u.grace), limit, after)
}

// AnonymizeAccount reports whether its transaction committed an anonymization.
// A cleanup error can accompany a committed change.
func (u *Anonymizer) AnonymizeAccount(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	var anonymized *domain.Account
	err := u.tx.WithTx(ctx, func(txCtx context.Context) error {
		account, err := u.accounts.GetForUpdate(txCtx, id)
		if errors.Is(err, domain.ErrAccountNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		if !account.IsAnonymizationDue(now, u.grace) {
			return nil
		}
		if err := u.profiles.DeleteProfile(txCtx, id); err != nil {
			return fmt.Errorf("delete profile: %w", err)
		}
		anonymized, err = u.accounts.Anonymize(txCtx, id, now, now.Add(-u.grace))
		return err
	})
	if err != nil || anonymized == nil {
		return false, err
	}

	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := u.sessions.RevokeAccountSessions(cleanup, id, anonymized.AuthVersion); err != nil {
		return true, fmt.Errorf("revoke anonymized account sessions: %w", err)
	}
	return true, nil
}
