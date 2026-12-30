package usecase

import (
	"context"
	"errors"

	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

var (
	ErrInvalidUpdate           = errors.New("invalid catalog update")
	ErrCategoryCycle           = errors.New("category cycle")
	ErrCategoryDepthExceeded   = errors.New("category depth exceeded")
	ErrInvalidMembership       = errors.New("invalid category membership")
	ErrPublicationRequirements = errors.New("publication requirements not met")
	ErrImagesProtocolRequired  = errors.New("catalog Images reference protocol is required")
)

type UseCase struct {
	repo Repository
	tx   TransactionManager
}

func New(repo Repository, tx TransactionManager) *UseCase {
	return &UseCase{repo: repo, tx: tx}
}

func (u *UseCase) write(ctx context.Context, fn func(context.Context) error) error {
	// A write owns the commit boundary and sets isolation before its first lock.
	if err := postgres.RequireNoTransaction(ctx); err != nil {
		return err
	}
	return u.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := u.repo.SetReadCommitted(ctx); err != nil {
			return err
		}
		return fn(ctx)
	})
}
