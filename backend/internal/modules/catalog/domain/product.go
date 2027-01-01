package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Unit string

const (
	UnitPiece Unit = "piece"
	UnitSet   Unit = "set"

	MaxProductTitleRunes = 200
	MaxPrice             = 1<<53 - 1
)

func (u Unit) IsValid() bool {
	return u == UnitPiece || u == UnitSet
}

var (
	ErrInvalidPrice       = errors.New("invalid product price")
	ErrInvalidUnit        = errors.New("invalid product unit")
	ErrInvalidWeight      = errors.New("invalid product weight")
	ErrInvalidDescription = errors.New("invalid product description")
)

type Product struct {
	ID          uuid.UUID
	Title       string
	Description *string
	Price       int64 // Kopecks per piece or set.
	Unit        Unit
	WeightGrams *int32
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Normalized checks local fields and returns a trimmed copy. Publication
// requirements depend on category and image state and are checked separately.
func (p Product) Normalized() (Product, error) {
	title, err := NormalizeProductTitle(p.Title)
	if err != nil {
		return Product{}, err
	}
	p.Title = title
	if p.Price <= 0 || p.Price > MaxPrice {
		return Product{}, ErrInvalidPrice
	}
	if !p.Unit.IsValid() {
		return Product{}, ErrInvalidUnit
	}
	if p.WeightGrams != nil && *p.WeightGrams <= 0 {
		return Product{}, ErrInvalidWeight
	}
	if p.Description != nil {
		raw := *p.Description
		description := strings.TrimSpace(raw)
		if !utf8.ValidString(raw) || strings.IndexFunc(raw, func(r rune) bool {
			return unicode.IsControl(r) && r != '\n' && r != '\t'
		}) >= 0 || utf8.RuneCountInString(description) > 5000 {
			return Product{}, ErrInvalidDescription
		}
		p.Description = &description
	}
	return p, nil
}

var (
	ErrInvalidCategoryIDs = errors.New("invalid product category IDs")
	ErrInvalidImageIDs    = errors.New("invalid product image IDs")
	ErrImageLimitExceeded = errors.New("product image limit exceeded")
)

type ProductImage struct {
	ImageID   uuid.UUID
	SortOrder int32
}

func ValidateCategoryIDs(ids []uuid.UUID) error {
	if len(ids) > 20 || !uniqueNonzeroIDs(ids) {
		return ErrInvalidCategoryIDs
	}
	return nil
}

func NewGallery(ids []uuid.UUID) ([]ProductImage, error) {
	if len(ids) > 5 {
		return nil, ErrImageLimitExceeded
	}
	if !uniqueNonzeroIDs(ids) {
		return nil, ErrInvalidImageIDs
	}
	images := make([]ProductImage, len(ids))
	for i, id := range ids {
		images[i] = ProductImage{ImageID: id, SortOrder: int32(i)}
	}
	return images, nil
}

func uniqueNonzeroIDs(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; id == uuid.Nil || duplicate {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func NormalizeProductTitle(title string) (string, error) {
	return normalizeTitle(title, MaxProductTitleRunes)
}
