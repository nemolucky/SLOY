package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
)

// Repository returns atomic snapshots. Mutation and cleanup results contain
// only domain state and operation outcomes.
type Repository interface {
	Get(ctx context.Context, accountID uuid.UUID) (domain.Basket, error)
	Add(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (repository.Mutation, error)
	SetQuantity(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (repository.Mutation, error)
	Remove(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID) (repository.Mutation, error)
	Clear(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID) (repository.Mutation, error)
	ClearIfRevision(ctx context.Context, accountID, revision uuid.UUID) (repository.CleanupResult, error)
	Delete(ctx context.Context, accountID uuid.UUID) error
}

type CatalogReader interface {
	LookupAvailable(ctx context.Context, ids []uuid.UUID) ([]AvailableProduct, error)
}

type AvailableProduct struct {
	ID          uuid.UUID
	Title       string
	UnitPrice   int64
	Unit        string
	MainImageID uuid.UUID
}

var _ Repository = (*repository.Redis)(nil)
