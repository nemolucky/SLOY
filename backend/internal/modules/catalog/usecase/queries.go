package usecase

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

type ProductPage struct {
	domain.ProductPage
	Offset, Limit int
}

func (u *UseCase) ListPublicProducts(ctx context.Context, in ProductListFilter) (ProductPage, error) {
	if in.IsActive != nil {
		return ProductPage{}, domain.ErrInvalidList
	}
	f, err := listFilter(in)
	if err != nil {
		return ProductPage{}, err
	}
	page, err := u.repo.ListPublicProducts(ctx, f)
	if err != nil {
		return ProductPage{}, err
	}
	return ProductPage{ProductPage: page, Offset: f.Offset, Limit: f.Limit}, nil
}

func (u *UseCase) ListAdminProducts(ctx context.Context, in ProductListFilter) (ProductPage, error) {
	f, err := listFilter(in)
	if err != nil {
		return ProductPage{}, err
	}
	page, err := u.repo.ListAdminProducts(ctx, f, in.IsActive)
	if err != nil {
		return ProductPage{}, err
	}
	return ProductPage{ProductPage: page, Offset: f.Offset, Limit: f.Limit}, nil
}

func listFilter(in ProductListFilter) (domain.ListFilter, error) {
	f := domain.ListFilter{CategoryID: in.CategoryID, Search: strings.TrimSpace(in.Search), Sort: in.Sort, Offset: in.Offset, Limit: 20}
	if in.Limit != nil {
		f.Limit = *in.Limit
	}
	if !utf8.ValidString(in.Search) || strings.IndexFunc(in.Search, unicode.IsControl) >= 0 || utf8.RuneCountInString(f.Search) > 200 ||
		f.Offset < 0 || f.Offset > 10000 || f.Limit < 1 || f.Limit > 100 || f.CategoryID != nil && *f.CategoryID == uuid.Nil {
		return domain.ListFilter{}, domain.ErrInvalidList
	}
	return f, nil
}

func (u *UseCase) GetPublicProduct(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	if id == uuid.Nil {
		return domain.ProductDetails{}, ErrInvalidUpdate
	}
	return u.repo.GetPublicProductDetails(ctx, id)
}

func (u *UseCase) GetAdminProduct(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	if id == uuid.Nil {
		return domain.ProductDetails{}, ErrInvalidUpdate
	}
	return u.repo.GetAdminProductDetails(ctx, id)
}

// GetAvailableProducts returns public projections for up to 50 distinct IDs.
func (u *UseCase) GetAvailableProducts(ctx context.Context, ids []uuid.UUID) ([]domain.AvailableProduct, error) {
	return u.repo.GetAvailableProducts(ctx, ids)
}
