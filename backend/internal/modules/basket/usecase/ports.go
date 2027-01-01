package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
)

// Repository returns atomic snapshots. Mutation and cleanup results contain
// only domain state and operation outcomes.
type Repository interface {
	Get(ctx context.Context, accountID uuid.UUID) (domain.Basket, error)
	Add(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (domain.Mutation, error)
	SetQuantity(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (domain.Mutation, error)
	Remove(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID) (domain.Mutation, error)
	Clear(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID) (domain.Mutation, error)
	ClearIfRevision(ctx context.Context, accountID, revision uuid.UUID) (domain.CleanupResult, error)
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
