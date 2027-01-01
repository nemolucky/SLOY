package domain_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
)

func TestBasketValidate(t *testing.T) {
	revision := uuid.New()
	nilRevision := uuid.Nil
	productID := uuid.New()
	item := domain.Item{ProductID: productID, Quantity: 1}

	tests := []struct {
		name      string
		basket    domain.Basket
		wantErr   error
		wantTotal int
	}{
		{name: "empty"},
		{name: "minimum quantity", basket: domain.Basket{Revision: &revision, Items: []domain.Item{item}}, wantTotal: 1},
		{name: "maximum quantity", basket: domain.Basket{Revision: &revision, Items: []domain.Item{{ProductID: productID, Quantity: 99}}}, wantTotal: 99},
		{name: "zero quantity", basket: domain.Basket{Revision: &revision, Items: []domain.Item{{ProductID: productID, Quantity: 0}}}, wantErr: domain.ErrInvalidQuantity},
		{name: "negative quantity", basket: domain.Basket{Revision: &revision, Items: []domain.Item{{ProductID: productID, Quantity: -1}}}, wantErr: domain.ErrInvalidQuantity},
		{name: "excess quantity", basket: domain.Basket{Revision: &revision, Items: []domain.Item{{ProductID: productID, Quantity: 100}}}, wantErr: domain.ErrInvalidQuantity},
		{name: "nil product UUID", basket: domain.Basket{Revision: &revision, Items: []domain.Item{{Quantity: 1}}}, wantErr: domain.ErrInvalidProductID},
		{name: "nil revision UUID", basket: domain.Basket{Revision: &nilRevision, Items: []domain.Item{item}}, wantErr: domain.ErrInvalidBasket},
		{name: "missing revision", basket: domain.Basket{Items: []domain.Item{item}}, wantErr: domain.ErrInvalidBasket},
		{name: "duplicate products", basket: domain.Basket{Revision: &revision, Items: []domain.Item{item, item}}, wantErr: domain.ErrInvalidBasket},
		{name: "empty with revision", basket: domain.Basket{Revision: &revision}, wantErr: domain.ErrInvalidBasket},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.basket.Validate(); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Validate() = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && tt.basket.TotalQuantity() != tt.wantTotal {
				t.Errorf("TotalQuantity() = %d, want %d", tt.basket.TotalQuantity(), tt.wantTotal)
			}
		})
	}
}

func TestBasketProductLimit(t *testing.T) {
	revision := uuid.New()
	items := make([]domain.Item, 51)
	for i := range items {
		items[i] = domain.Item{ProductID: uuid.UUID{15: byte(i + 1)}, Quantity: 99}
	}
	basket := domain.Basket{Revision: &revision, Items: items[:50]}
	if err := basket.Validate(); err != nil {
		t.Fatalf("50 products: %v", err)
	}
	if domain.MaxTotalQuantity != 4950 {
		t.Errorf("MaxTotalQuantity = %d, want 4950", domain.MaxTotalQuantity)
	}
	if got := basket.TotalQuantity(); got != 4950 {
		t.Errorf("TotalQuantity() = %d, want 4950", got)
	}

	basket.Items = items
	if err := basket.Validate(); !errors.Is(err, domain.ErrInvalidBasket) {
		t.Errorf("51 products: got %v, want ErrInvalidBasket", err)
	}
}

func TestBasketSnapshot(t *testing.T) {
	accountID, revision := uuid.New(), uuid.New()
	item := domain.Item{ProductID: uuid.New(), Quantity: 2}
	basket := domain.Basket{Revision: &revision, Items: []domain.Item{item}}

	if _, err := basket.Snapshot(uuid.Nil); !errors.Is(err, domain.ErrInvalidBasket) {
		t.Errorf("nil account: got %v, want ErrInvalidBasket", err)
	}
	if _, err := (domain.Basket{}).Snapshot(accountID); !errors.Is(err, domain.ErrInvalidBasket) {
		t.Errorf("empty basket: got %v, want ErrInvalidBasket", err)
	}

	snapshot, err := basket.Snapshot(accountID)
	if err != nil {
		t.Fatal(err)
	}
	capturedRevision := revision
	revision = uuid.New()
	basket.Items[0].Quantity = 3
	if snapshot.AccountID != accountID || snapshot.Revision != capturedRevision || len(snapshot.Items) != 1 || snapshot.Items[0] != item {
		t.Fatalf("unexpected snapshot after basket mutation: %+v", snapshot)
	}
	snapshot.Items[0].Quantity = 4
	if basket.Items[0].Quantity != 3 {
		t.Fatal("snapshot mutation changed the basket")
	}

	basket.Items[0].Quantity = 0
	if _, err := basket.Snapshot(accountID); !errors.Is(err, domain.ErrInvalidQuantity) {
		t.Errorf("invalid state: got %v, want ErrInvalidQuantity", err)
	}
}
