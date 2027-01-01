package app

import (
	"context"

	"github.com/google/uuid"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

type basketCatalog struct {
	lookup func(context.Context, []uuid.UUID) ([]domain.AvailableProduct, error)
}

var _ basket.CatalogReader = basketCatalog{}

func (a basketCatalog) LookupAvailable(ctx context.Context, ids []uuid.UUID) ([]basket.AvailableProduct, error) {
	products, err := a.lookup(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]basket.AvailableProduct, 0, len(products))
	for _, product := range products {
		result = append(result, basket.AvailableProduct{
			ID: product.ID, Title: product.Title, UnitPrice: product.Price,
			Unit: string(product.Unit), MainImageID: product.MainImageID,
		})
	}
	return result, nil
}
