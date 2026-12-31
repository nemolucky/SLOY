package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	imagedomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

type TransactionManager interface {
	WithTx(context.Context, func(context.Context) error) error
}

type Repository interface {
	SetReadCommitted(context.Context) error
	LockCategoryTree(context.Context) error
	LockCategoryTreeShared(context.Context) error
	CategoryHierarchy(context.Context, uuid.UUID) (domain.Hierarchy, error)
	CreateCategory(context.Context, *uuid.UUID, string) (domain.Category, error)
	GetCategory(context.Context, uuid.UUID) (domain.Category, error)
	UpdateCategory(context.Context, domain.Category) (domain.Category, error)
	ListCategories(context.Context) ([]domain.CategoryState, error)
	PublicCategories(context.Context) ([]domain.CategoryState, error)
	CategoriesByID(context.Context, []uuid.UUID) ([]domain.CategoryState, error)
	CreateProduct(context.Context, domain.Product) (domain.Product, error)
	GetProductForUpdate(context.Context, uuid.UUID) (domain.Product, error)
	GetProductForMutation(context.Context, uuid.UUID) (domain.ProductDetails, error)
	UpdateProduct(context.Context, domain.Product) (domain.Product, error)
	TouchProduct(context.Context, uuid.UUID) (domain.Product, error)
	ReplaceProductCategories(context.Context, uuid.UUID, []uuid.UUID) error
	UpsertNutrition(context.Context, uuid.UUID, domain.Nutrition) error
	DeleteNutrition(context.Context, uuid.UUID) error
	ReplaceProductGallery(context.Context, uuid.UUID, []uuid.UUID) error
	GetAvailableProducts(context.Context, []uuid.UUID) ([]domain.AvailableProduct, error)
	ListPublicProducts(context.Context, domain.ListFilter) (domain.ProductPage, error)
	ListAdminProducts(context.Context, domain.ListFilter, *bool) (domain.ProductPage, error)
	GetPublicProductDetails(context.Context, uuid.UUID) (domain.ProductDetails, error)
	GetAdminProductDetails(context.Context, uuid.UUID) (domain.ProductDetails, error)
}

type Images interface {
	LockPublicAttachments(ctx context.Context, affected, retained []uuid.UUID) error
	DeletePublicReady(context.Context, uuid.UUID) error
	ListPublicReady(context.Context, bool, int, int) ([]imagedomain.PublicImageEntry, error)
}
