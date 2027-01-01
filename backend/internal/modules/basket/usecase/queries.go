package usecase

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
)

type Blocker string

const (
	EmptyBasket      Blocker = "empty_basket"
	UnavailableItems Blocker = "unavailable_items"
	AmountOverflow   Blocker = "amount_overflow"
)

type View struct {
	Revision         *uuid.UUID
	Items            []ItemView
	TotalQuantity    int
	SubtotalPrice    *int64
	CanCheckout      bool
	CheckoutBlockers []Blocker
}

type ItemView struct {
	ProductID   uuid.UUID
	Quantity    int
	IsAvailable bool
	Title       *string
	Unit        *string
	UnitPrice   *int64
	TotalPrice  *int64
	ImageID     *uuid.UUID
}

func (u *UseCase) Get(ctx context.Context, accountID uuid.UUID) (View, error) {
	if err := validateInput(accountID, nil); err != nil {
		return View{}, err
	}
	basket, err := u.repo.Get(ctx, accountID)
	if err != nil {
		return View{}, fmt.Errorf("get basket: %w", err)
	}
	return u.enrich(ctx, basket)
}

func (u *UseCase) enrich(ctx context.Context, basket domain.Basket) (View, error) {
	if err := basket.Validate(); err != nil {
		return View{}, fmt.Errorf("invalid repository snapshot: %w", err)
	}
	view := View{
		Items:            make([]ItemView, 0, len(basket.Items)),
		CheckoutBlockers: []Blocker{},
		TotalQuantity:    basket.TotalQuantity(),
	}
	if len(basket.Items) == 0 {
		view.SubtotalPrice = new(int64)
		view.CheckoutBlockers = append(view.CheckoutBlockers, EmptyBasket)
		return view, nil
	}
	revision := *basket.Revision
	view.Revision = &revision

	ids := make([]uuid.UUID, 0, len(basket.Items))
	for _, item := range basket.Items {
		ids = append(ids, item.ProductID)
	}
	products, err := u.lookup(ctx, ids)
	if err != nil {
		return View{}, err
	}

	var subtotal int64
	var unavailable, overflow bool
	for _, item := range basket.Items {
		line := ItemView{ProductID: item.ProductID, Quantity: item.Quantity}
		if product, ok := products[item.ProductID]; ok {
			line.IsAvailable = true
			line.Title, line.Unit = &product.Title, &product.Unit
			line.UnitPrice, line.ImageID = &product.UnitPrice, &product.MainImageID
			if total, ok := lineTotal(product.UnitPrice, item.Quantity); ok {
				line.TotalPrice = &total
				if next, ok := addAmount(subtotal, total); ok {
					subtotal = next
				} else {
					overflow = true
				}
			} else {
				overflow = true
			}
		} else {
			unavailable = true
		}
		view.Items = append(view.Items, line)
	}
	slices.SortFunc(view.Items, func(a, b ItemView) int {
		return bytes.Compare(a.ProductID[:], b.ProductID[:])
	})
	if unavailable {
		view.CheckoutBlockers = append(view.CheckoutBlockers, UnavailableItems)
	}
	if overflow {
		view.CheckoutBlockers = append(view.CheckoutBlockers, AmountOverflow)
	}
	view.CanCheckout = len(view.CheckoutBlockers) == 0
	if view.CanCheckout {
		view.SubtotalPrice = &subtotal
	}
	return view, nil
}

func (u *UseCase) lookup(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]AvailableProduct, error) {
	requested := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		requested[id] = struct{}{}
	}
	products, err := u.catalog.LookupAvailable(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("lookup basket products: %w: %w", ErrCatalogUnavailable, err)
	}
	if len(products) > len(requested) {
		return nil, fmt.Errorf("%w: too many products", ErrInvalidProjection)
	}
	available := make(map[uuid.UUID]AvailableProduct, len(products))
	for _, product := range products {
		if _, ok := requested[product.ID]; !ok {
			return nil, fmt.Errorf("%w: unexpected product ID", ErrInvalidProjection)
		}
		if _, duplicate := available[product.ID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate product ID", ErrInvalidProjection)
		}
		if product.UnitPrice <= 0 || product.UnitPrice > maxSafePrice {
			return nil, fmt.Errorf("%w: invalid unit price", ErrInvalidProjection)
		}
		if product.Unit != "piece" && product.Unit != "set" {
			return nil, fmt.Errorf("%w: invalid unit", ErrInvalidProjection)
		}
		// The CatalogReader contract caps normalized titles at 200 UTF-8 runes.
		const maxTitleRunes = 200
		if len(product.Title) > maxTitleRunes*utf8.UTFMax || !utf8.ValidString(product.Title) ||
			utf8.RuneCountInString(product.Title) > maxTitleRunes {
			return nil, fmt.Errorf("%w: invalid title size or encoding", ErrInvalidProjection)
		}
		if strings.TrimSpace(product.Title) == "" || product.MainImageID == uuid.Nil {
			return nil, fmt.Errorf("%w: missing title or main image", ErrInvalidProjection)
		}
		available[product.ID] = product
	}
	return available, nil
}
