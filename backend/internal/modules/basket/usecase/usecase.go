package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
)

var (
	ErrInvalidArguments   = errors.New("invalid basket arguments")
	ErrProductUnavailable = errors.New("basket product unavailable")
	ErrCatalogUnavailable = errors.New("basket Catalog unavailable")
	ErrInvalidProjection  = errors.New("invalid basket Catalog projection")
	ErrEmptyBasket        = errors.New("basket is empty")
)

type UseCase struct {
	repo    Repository
	catalog CatalogReader
}

func New(repo Repository, catalog CatalogReader) *UseCase {
	return &UseCase{repo: repo, catalog: catalog}
}

func (u *UseCase) GetSnapshot(ctx context.Context, accountID, expected uuid.UUID) (domain.Snapshot, error) {
	if err := validateInput(accountID, &expected); err != nil {
		return domain.Snapshot{}, err
	}
	basket, err := u.repo.Get(ctx, accountID)
	if err != nil {
		return domain.Snapshot{}, fmt.Errorf("capture basket snapshot: %w", err)
	}
	if len(basket.Items) == 0 && basket.Revision == nil {
		return domain.Snapshot{}, ErrEmptyBasket
	}
	if !matchesRevision(basket.Revision, &expected) {
		return domain.Snapshot{}, repository.ErrRevisionConflict
	}
	return basket.Snapshot(accountID)
}

func (u *UseCase) ClearIfRevision(ctx context.Context, accountID, revision uuid.UUID) (repository.CleanupResult, error) {
	if err := validateInput(accountID, &revision); err != nil {
		return 0, err
	}
	return u.repo.ClearIfRevision(ctx, accountID, revision)
}

// DeleteAnonymizedAccountBasket relies on the repository operation timeout.
func (u *UseCase) DeleteAnonymizedAccountBasket(ctx context.Context, accountID uuid.UUID) error {
	if err := validateInput(accountID, nil); err != nil {
		return err
	}
	return u.repo.Delete(ctx, accountID)
}

func validateInput(accountID uuid.UUID, expected *uuid.UUID) error {
	if accountID == uuid.Nil {
		return fmt.Errorf("%w: account ID is required", ErrInvalidArguments)
	}
	if expected != nil && *expected == uuid.Nil {
		return fmt.Errorf("%w: invalid expected revision", ErrInvalidArguments)
	}
	return nil
}

func matchesRevision(current, expected *uuid.UUID) bool {
	if current == nil || expected == nil {
		return current == expected
	}
	return *current == *expected
}
