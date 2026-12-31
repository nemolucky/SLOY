package repository

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
)

const (
	BasketTTL     = 30 * 24 * time.Hour
	revisionField = "_revision"
	maxHashFields = domain.MaxProducts + 1
)

var ErrCorruptedBasket = errors.New("corrupted basket hash")

func BasketKey(accountID uuid.UUID) (string, error) {
	if accountID == uuid.Nil {
		return "", fmt.Errorf("%w: Redis key requires a nonzero account ID", domain.ErrInvalidBasket)
	}
	return "basket:" + accountID.String(), nil
}

// DecodeHash decodes HGETALL fields. An empty result represents a missing key.
func DecodeHash(fields map[string]string) (domain.Basket, error) {
	if len(fields) == 0 {
		return domain.Basket{}, nil
	}
	if len(fields) > maxHashFields {
		return domain.Basket{}, fmt.Errorf("%w: more than %d fields", ErrCorruptedBasket, maxHashFields)
	}

	revision, ok := parseStoredUUID(fields[revisionField])
	if !ok {
		return domain.Basket{}, fmt.Errorf("%w: missing or invalid revision", ErrCorruptedBasket)
	}

	basket := domain.Basket{
		Revision: &revision,
		Items:    make([]domain.Item, 0, len(fields)-1),
	}
	for field, value := range fields {
		if field == revisionField {
			continue
		}
		productID, ok := parseStoredUUID(field)
		if !ok {
			return domain.Basket{}, fmt.Errorf("%w: invalid product field", ErrCorruptedBasket)
		}
		quantity, err := strconv.Atoi(value)
		if err != nil || strconv.Itoa(quantity) != value {
			return domain.Basket{}, fmt.Errorf("%w: invalid quantity encoding", ErrCorruptedBasket)
		}
		basket.Items = append(basket.Items, domain.Item{ProductID: productID, Quantity: quantity})
	}
	if err := basket.Validate(); err != nil {
		return domain.Basket{}, fmt.Errorf("%w: %w", ErrCorruptedBasket, err)
	}

	slices.SortFunc(basket.Items, func(a, b domain.Item) int {
		return bytes.Compare(a.ProductID[:], b.ProductID[:])
	})
	return basket, nil
}

func parseStoredUUID(value string) (uuid.UUID, bool) {
	id, err := uuid.Parse(value)
	return id, err == nil && id != uuid.Nil && id.String() == value
}
