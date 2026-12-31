package usecase

import (
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

// Field is a Catalog command field. Present with a nil Value denotes explicit null.
type Field[T any] struct {
	Present bool
	Value   *T
}

type CreateCategoryInput struct {
	Title    string
	ParentID *uuid.UUID
}

type UpdateCategoryInput struct {
	Title    Field[string]
	ParentID Field[uuid.UUID]
	IsActive Field[bool]
}

type CreateProductInput struct {
	Title                 string
	Description           *string
	Price                 int64
	Unit                  domain.Unit
	WeightGrams           *int32
	Nutrition             *domain.Nutrition
	CategoryIDs, ImageIDs []uuid.UUID
}

type UpdateProductInput struct {
	Title                 Field[string]
	Description           Field[string]
	Price                 Field[int64]
	Unit                  Field[domain.Unit]
	WeightGrams           Field[int32]
	Nutrition             Field[NutritionUpdate]
	CategoryIDs, ImageIDs Field[[]uuid.UUID]
	IsActive              Field[bool]
}

type NutritionUpdate struct {
	Calories, Protein, Fat, Carbohydrates Field[int32]
}

func (n NutritionUpdate) empty() bool {
	return !n.Calories.Present && !n.Protein.Present && !n.Fat.Present && !n.Carbohydrates.Present
}

type ProductListFilter struct {
	CategoryID   *uuid.UUID
	Search, Sort string
	Offset       int
	Limit        *int
	IsActive     *bool
}
