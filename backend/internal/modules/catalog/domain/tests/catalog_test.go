package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

func TestCategoryNormalized(t *testing.T) {
	id, parent, zero := uuid.New(), uuid.New(), uuid.Nil
	for _, tc := range []struct {
		name, title string
		parent      *uuid.UUID
		want        error
	}{
		{name: "root", title: "  Торты  "},
		{name: "child", title: "Муссовые", parent: &parent},
		{name: "empty", want: domain.ErrInvalidTitle},
		{name: "blank", title: "  ", want: domain.ErrInvalidTitle},
		{name: "maximum Unicode", title: strings.Repeat("Я", 100)},
		{name: "above maximum", title: strings.Repeat("Я", 101), want: domain.ErrInvalidTitle},
		{name: "invalid UTF-8", title: "\xff", want: domain.ErrInvalidTitle},
		{name: "control", title: "Торт\n", want: domain.ErrInvalidTitle},
		{name: "zero parent", title: "Торт", parent: &zero, want: domain.ErrInvalidParent},
		{name: "self-parent", title: "Торт", parent: &id, want: domain.ErrInvalidParent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := domain.Category{ID: id, ParentID: tc.parent, Title: tc.title, IsActive: true}
			got, err := input.Normalized()
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && (got.Title != strings.TrimSpace(tc.title) || got.ID != id || got.ParentID != tc.parent || !got.IsActive) {
				t.Fatalf("unexpected category: %+v", got)
			}
		})
	}
}

func TestProductNormalized(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*domain.Product)
		wantErr error
	}{
		{name: "piece, min price and nullable fields"},
		{name: "set", change: func(p *domain.Product) { p.Unit = domain.UnitSet }},
		{name: "invalid unit", change: func(p *domain.Product) { p.Unit = "kg" }, wantErr: domain.ErrInvalidUnit},
		{name: "empty unit", change: func(p *domain.Product) { p.Unit = "" }, wantErr: domain.ErrInvalidUnit},
		{name: "zero price", change: func(p *domain.Product) { p.Price = 0 }, wantErr: domain.ErrInvalidPrice},
		{name: "negative price", change: func(p *domain.Product) { p.Price = -1 }, wantErr: domain.ErrInvalidPrice},
		{name: "maximum price", change: func(p *domain.Product) { p.Price = domain.MaxPrice }},
		{name: "above maximum price", change: func(p *domain.Product) { p.Price = domain.MaxPrice + 1 }, wantErr: domain.ErrInvalidPrice},
		{name: "positive weight", change: func(p *domain.Product) { v := int32(700); p.WeightGrams = &v }},
		{name: "zero weight", change: func(p *domain.Product) { v := int32(0); p.WeightGrams = &v }, wantErr: domain.ErrInvalidWeight},
		{name: "negative weight", change: func(p *domain.Product) { v := int32(-1); p.WeightGrams = &v }, wantErr: domain.ErrInvalidWeight},
		{name: "maximum title", change: func(p *domain.Product) { p.Title = strings.Repeat("Я", 200) }},
		{name: "above maximum title", change: func(p *domain.Product) { p.Title = strings.Repeat("Я", 201) }, wantErr: domain.ErrInvalidTitle},
		{name: "multiline description", change: func(p *domain.Product) { v := "  Первый\n\tВторой  "; p.Description = &v }},
		{name: "empty description retained", change: func(p *domain.Product) { v := "  "; p.Description = &v }},
		{name: "maximum description", change: func(p *domain.Product) { v := strings.Repeat("Я", 5000); p.Description = &v }},
		{name: "above maximum description", change: func(p *domain.Product) { v := strings.Repeat("Я", 5001); p.Description = &v }, wantErr: domain.ErrInvalidDescription},
		{name: "control in description", change: func(p *domain.Product) { v := "x\x00"; p.Description = &v }, wantErr: domain.ErrInvalidDescription},
		{name: "invalid UTF-8 in description", change: func(p *domain.Product) { v := "\xff"; p.Description = &v }, wantErr: domain.ErrInvalidDescription},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := domain.Product{Title: "  Медовик  ", Price: 1, Unit: domain.UnitPiece}
			if tc.change != nil {
				tc.change(&input)
			}
			got, err := input.Normalized()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			if got.Title != strings.TrimSpace(input.Title) || got.IsActive || got.WeightGrams != input.WeightGrams {
				t.Fatalf("unexpected product: %+v", got)
			}
			if input.Description == nil {
				if got.Description != nil {
					t.Fatal("nil description became present")
				}
			} else if got.Description == nil || got.Description == input.Description || *got.Description != strings.TrimSpace(*input.Description) {
				t.Fatal("expected a normalized copy of the description")
			}
		})
	}
}

func TestNutrition(t *testing.T) {
	zero, one, kcal, grams := int32(0), int32(1), int32(9_999_999), int32(10_000)
	overKcal, overGrams, negative := kcal+1, grams+1, int32(-1)
	exact := int32(32_050)
	for _, tc := range []struct {
		name  string
		value domain.Nutrition
		empty bool
		want  error
	}{
		{name: "all-null is absent", empty: true},
		{name: "exact partial hundredths", value: domain.Nutrition{Calories: &exact}},
		{name: "zero is present", value: domain.Nutrition{Calories: &zero, Protein: &zero}},
		{name: "all fields at precision bounds", value: domain.Nutrition{Calories: &kcal, Protein: &grams, Fat: &one, Carbohydrates: &grams}},
		{name: "negative calorie", value: domain.Nutrition{Calories: &negative}, want: domain.ErrInvalidNutrition},
		{name: "negative fat", value: domain.Nutrition{Fat: &negative}, want: domain.ErrInvalidNutrition},
		{name: "over SQL precision", value: domain.Nutrition{Calories: &overKcal}, want: domain.ErrInvalidNutrition},
		{name: "over gram limit", value: domain.Nutrition{Carbohydrates: &overGrams}, want: domain.ErrInvalidNutrition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.value.Empty(); got != tc.empty {
				t.Fatalf("Empty = %v, want %v", got, tc.empty)
			}
			if err := tc.value.Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidateCategoryIDs(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	many := make([]uuid.UUID, 21)
	for i := range many {
		many[i] = uuid.New()
	}
	for _, tc := range []struct {
		name string
		ids  []uuid.UUID
		want error
	}{
		{name: "empty"},
		{name: "valid", ids: []uuid.UUID{first, second}},
		{name: "zero", ids: []uuid.UUID{uuid.Nil}, want: domain.ErrInvalidCategoryIDs},
		{name: "duplicate", ids: []uuid.UUID{first, second, first}, want: domain.ErrInvalidCategoryIDs},
		{name: "maximum", ids: many[:20]},
		{name: "over maximum", ids: many, want: domain.ErrInvalidCategoryIDs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := domain.ValidateCategoryIDs(tc.ids); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNewGallery(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	for _, tc := range []struct {
		name string
		ids  []uuid.UUID
		want error
	}{
		{name: "empty"},
		{name: "one", ids: ids[:1]},
		{name: "five in input order", ids: ids[:5]},
		{name: "six", ids: ids, want: domain.ErrImageLimitExceeded},
		{name: "duplicate", ids: []uuid.UUID{ids[0], ids[0]}, want: domain.ErrInvalidImageIDs},
		{name: "zero", ids: []uuid.UUID{uuid.Nil}, want: domain.ErrInvalidImageIDs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.NewGallery(tc.ids)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err != nil {
				return
			}
			if len(got) != len(tc.ids) {
				t.Fatalf("length = %d, want %d", len(got), len(tc.ids))
			}
			for i, image := range got {
				if image.ImageID != tc.ids[i] || image.SortOrder != int32(i) {
					t.Fatalf("image at %d = %+v, want ID %v and position %d", i, image, tc.ids[i], i)
				}
			}
		})
	}
}
