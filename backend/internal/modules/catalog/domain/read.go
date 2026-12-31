package domain

import (
	"errors"

	"github.com/google/uuid"
)

var ErrInvalidProductBatch = errors.New("invalid catalog product batch")

type CategoryState struct {
	Category
	EffectiveActive bool
}

type Hierarchy struct {
	// Ancestors includes the requested category, first, then its parents.
	Ancestors []uuid.UUID
	// Descendants excludes the requested category.
	Descendants     []uuid.UUID
	Depth, Height   int
	EffectiveActive bool
}

type ListFilter struct {
	CategoryID    *uuid.UUID
	Search        string
	Sort          string
	Offset, Limit int
}

type CategoryRef struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

type Membership struct {
	CategoryRef
	ParentID        *uuid.UUID    `json:"parent_id"`
	IsActive        bool          `json:"is_active"`
	EffectiveActive bool          `json:"effective_active"`
	Path            []CategoryRef `json:"path"`
}

type ProductCard struct {
	Product
	Visible    bool
	ImageID    *uuid.UUID
	Categories []Membership
}

type ProductPage struct {
	Items   []ProductCard
	HasMore bool
}

type ProductDetails struct {
	Product
	Visible    bool
	Nutrition  *Nutrition
	Categories []Membership
	Images     []ProductImage
}

type AvailableProduct struct {
	ID          uuid.UUID
	Title       string
	Price       int64
	Unit        Unit
	MainImageID uuid.UUID
}
