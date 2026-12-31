package http

import (
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

type UseCase interface {
	ListPublicCategories(context.Context) ([]*usecase.CategoryNode, error)
	ListAdminCategories(context.Context) ([]*usecase.CategoryNode, error)
	CreateCategory(context.Context, usecase.CreateCategoryInput) (*usecase.CategoryNode, error)
	UpdateCategory(context.Context, uuid.UUID, usecase.UpdateCategoryInput) (*usecase.CategoryNode, error)
	ListPublicProducts(context.Context, usecase.ProductListFilter) (usecase.ProductPage, error)
	ListAdminProducts(context.Context, usecase.ProductListFilter) (usecase.ProductPage, error)
	GetPublicProduct(context.Context, uuid.UUID) (domain.ProductDetails, error)
	GetAdminProduct(context.Context, uuid.UUID) (domain.ProductDetails, error)
	CreateProduct(context.Context, usecase.CreateProductInput) (domain.ProductDetails, error)
	UpdateProduct(context.Context, uuid.UUID, usecase.UpdateProductInput) (domain.ProductDetails, error)
	ListAdminImages(context.Context, bool, int, *int) (usecase.ImagePage, error)
	DeleteAdminImage(context.Context, uuid.UUID) error
}

type ImageUploader interface {
	Upload(context.Context, uuid.UUID, images.Visibility, io.Reader) (*images.Image, error)
}
