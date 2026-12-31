package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

func field[T any](v T) Field[T] { return Field[T]{Present: true, Value: &v} }

func TestUpdateCommand(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name  string
		input UpdateProductInput
		want  error
	}{
		{"empty", UpdateProductInput{}, ErrInvalidUpdate},
		{"null price", UpdateProductInput{Price: Field[int64]{Present: true}}, ErrInvalidUpdate},
		{"clear weight", UpdateProductInput{WeightGrams: Field[int32]{Present: true}}, nil},
		{"clear categories", UpdateProductInput{CategoryIDs: field([]uuid.UUID{})}, nil},
		{"duplicate membership", UpdateProductInput{CategoryIDs: field([]uuid.UUID{uuid.Nil, uuid.Nil})}, domain.ErrInvalidCategoryIDs},
		{"empty nutrition object", UpdateProductInput{Nutrition: field(NutritionUpdate{})}, ErrInvalidUpdate},
		{"null images", UpdateProductInput{ImageIDs: Field[[]uuid.UUID]{Present: true}}, ErrInvalidUpdate},
		{"duplicate images", UpdateProductInput{ImageIDs: field([]uuid.UUID{id, id})}, domain.ErrInvalidImageIDs},
		{"nil image", UpdateProductInput{ImageIDs: field([]uuid.UUID{uuid.Nil})}, domain.ErrInvalidImageIDs},
		{"too many images", UpdateProductInput{ImageIDs: field(make([]uuid.UUID, 6))}, domain.ErrImageLimitExceeded},
		{"image clear", UpdateProductInput{IsActive: field(false), ImageIDs: field([]uuid.UUID{})}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.input.validate(); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNutritionMerge(t *testing.T) {
	zero, protein := int32(0), int32(520)
	current := &domain.Nutrition{Protein: &protein}
	changed, err := mergeNutrition(current, field(NutritionUpdate{Calories: field(zero)}))
	if err != nil || changed == nil || changed.Calories == nil || *changed.Calories != 0 || changed.Protein == nil || *changed.Protein != 520 || current.Calories != nil {
		t.Fatalf("merge lost zero, protein or changed source: %+v, %v", changed, err)
	}
	cleared, err := mergeNutrition(current, field(NutritionUpdate{Protein: Field[int32]{Present: true}}))
	if err != nil || cleared != nil {
		t.Fatalf("all-null nutrition: %+v, %v", cleared, err)
	}
}

func TestCategoryTreeRejectsDisconnectedCycle(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	_, _, err := categoryTree([]domain.CategoryState{
		{Category: domain.Category{ID: a, ParentID: &b}},
		{Category: domain.Category{ID: b, ParentID: &a}},
	})
	if !errors.Is(err, domain.ErrInvalidTree) {
		t.Fatalf("cycle error: %v", err)
	}
}

type commitFailure struct{ err error }

func (tx commitFailure) WithTx(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	return tx.err
}

type createRepo struct{ Repository }

func (createRepo) SetReadCommitted(context.Context) error { return nil }
func (createRepo) CreateProduct(_ context.Context, p domain.Product) (domain.Product, error) {
	p.ID = uuid.New()
	return p, nil
}
func (createRepo) GetAdminProductDetails(_ context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	return domain.ProductDetails{Product: domain.Product{ID: id}}, nil
}

func TestCommitFailureDoesNotReturnProduct(t *testing.T) {
	failure := errors.New("commit failed")
	u := New(createRepo{}, commitFailure{err: failure}, nil)
	p, err := u.CreateProduct(t.Context(), CreateProductInput{Title: "Cake", Price: 1, Unit: domain.UnitPiece})
	if !errors.Is(err, failure) || p.ID != uuid.Nil {
		t.Fatalf("uncommitted product returned: %+v, %v", p, err)
	}
}
