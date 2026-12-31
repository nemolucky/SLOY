package usecase

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
)

// CommittedError reports that the repository confirmed a mutation before
// enrichment failed. Revision is nil if the resulting basket is empty.
type CommittedError struct {
	Revision *uuid.UUID
	Err      error
}

func (e *CommittedError) Error() string {
	return "basket mutation committed but view unavailable: " + e.Err.Error()
}

func (e *CommittedError) Unwrap() error { return e.Err }

func (u *UseCase) Add(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, productID uuid.UUID, quantity int) (View, error) {
	if err := validateQuantityInput(accountID, expected, productID, quantity); err != nil {
		return View{}, err
	}
	if err := u.requireAvailable(ctx, productID); err != nil {
		return View{}, err
	}
	result, err := u.repo.Add(ctx, accountID, expected, uuid.New(), productID, quantity)
	return u.mutationView(ctx, result, err)
}

func (u *UseCase) SetQuantity(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, productID uuid.UUID, quantity int) (View, error) {
	if err := validateQuantityInput(accountID, expected, productID, quantity); err != nil {
		return View{}, err
	}
	current, err := u.repo.Get(ctx, accountID)
	if err != nil {
		return View{}, fmt.Errorf("read basket before set quantity: %w", err)
	}
	if !matchesRevision(current.Revision, expected) {
		return View{}, repository.ErrRevisionConflict
	}
	for _, item := range current.Items {
		if item.ProductID != productID {
			continue
		}
		if quantity > item.Quantity {
			if err := u.requireAvailable(ctx, productID); err != nil {
				return View{}, err
			}
		}
		// The preliminary read only determines direction. The write must
		// check the same expected revision even for an unchanged quantity.
		result, err := u.repo.SetQuantity(ctx, accountID, expected, uuid.New(), productID, quantity)
		return u.mutationView(ctx, result, err)
	}
	return View{}, repository.ErrItemNotFound
}

func (u *UseCase) Remove(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, productID uuid.UUID) (View, error) {
	if err := validateInput(accountID, expected); err != nil {
		return View{}, err
	}
	if productID == uuid.Nil {
		return View{}, domain.ErrInvalidProductID
	}
	result, err := u.repo.Remove(ctx, accountID, expected, uuid.New(), productID)
	return u.mutationView(ctx, result, err)
}

func (u *UseCase) Clear(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID) (View, error) {
	if err := validateInput(accountID, expected); err != nil {
		return View{}, err
	}
	result, err := u.repo.Clear(ctx, accountID, expected)
	return u.mutationView(ctx, result, err)
}

func (u *UseCase) requireAvailable(ctx context.Context, productID uuid.UUID) error {
	products, err := u.lookup(ctx, []uuid.UUID{productID})
	if err != nil {
		return err
	}
	if _, found := products[productID]; !found {
		return ErrProductUnavailable
	}
	return nil
}

func (u *UseCase) mutationView(ctx context.Context, result repository.Mutation, err error) (View, error) {
	if err != nil {
		return View{}, err
	}
	view, err := u.enrich(ctx, result.Basket)
	if err != nil && result.Changed {
		failure := &CommittedError{Err: err}
		if result.Basket.Revision != nil {
			revision := *result.Basket.Revision
			failure.Revision = &revision
		}
		return View{}, failure
	}
	return view, err
}

func validateQuantityInput(accountID uuid.UUID, expected *uuid.UUID, productID uuid.UUID, quantity int) error {
	if err := validateInput(accountID, expected); err != nil {
		return err
	}
	if productID == uuid.Nil {
		return domain.ErrInvalidProductID
	}
	if quantity < domain.MinQuantity || quantity > domain.MaxQuantity {
		return domain.ErrInvalidQuantity
	}
	return nil
}
