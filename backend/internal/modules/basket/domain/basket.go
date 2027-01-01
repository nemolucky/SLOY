package domain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

const (
	MaxProducts      = 50
	MinQuantity      = 1
	MaxQuantity      = 99
	MaxTotalQuantity = MaxProducts * MaxQuantity
)

var (
	ErrInvalidBasket    = errors.New("invalid basket")
	ErrInvalidProductID = errors.New("invalid product ID")
	ErrInvalidQuantity  = errors.New("invalid quantity")
)

type Basket struct {
	Revision *uuid.UUID
	Items    []Item
}

type Item struct {
	ProductID uuid.UUID
	Quantity  int
}

type Snapshot struct {
	AccountID uuid.UUID
	Revision  uuid.UUID
	Items     []Item
}

func (b Basket) Validate() error {
	if len(b.Items) == 0 {
		if b.Revision != nil {
			return fmt.Errorf("%w: empty basket has a revision", ErrInvalidBasket)
		}
		return nil
	}
	if b.Revision == nil || *b.Revision == uuid.Nil {
		return fmt.Errorf("%w: non-empty basket requires a nonzero revision", ErrInvalidBasket)
	}
	if len(b.Items) > MaxProducts {
		return fmt.Errorf("%w: more than %d products", ErrInvalidBasket, MaxProducts)
	}

	seen := make(map[uuid.UUID]struct{}, len(b.Items))
	for i, item := range b.Items {
		if item.ProductID == uuid.Nil {
			return fmt.Errorf("item %d: %w", i, ErrInvalidProductID)
		}
		if item.Quantity < MinQuantity || item.Quantity > MaxQuantity {
			return fmt.Errorf("item %d: %w", i, ErrInvalidQuantity)
		}
		if _, duplicate := seen[item.ProductID]; duplicate {
			return fmt.Errorf("%w: duplicate product at item %d", ErrInvalidBasket, i)
		}
		seen[item.ProductID] = struct{}{}
	}
	return nil
}

// TotalQuantity sums the quantities of a validated basket.
func (b Basket) TotalQuantity() int {
	total := 0
	for _, item := range b.Items {
		total += item.Quantity
	}
	return total
}

func (b Basket) Snapshot(accountID uuid.UUID) (Snapshot, error) {
	if accountID == uuid.Nil {
		return Snapshot{}, fmt.Errorf("%w: snapshot requires a nonzero account ID", ErrInvalidBasket)
	}
	if err := b.Validate(); err != nil {
		return Snapshot{}, err
	}
	if len(b.Items) == 0 {
		return Snapshot{}, fmt.Errorf("%w: cannot capture an empty basket", ErrInvalidBasket)
	}
	return Snapshot{
		AccountID: accountID,
		Revision:  *b.Revision,
		Items:     slices.Clone(b.Items),
	}, nil
}
