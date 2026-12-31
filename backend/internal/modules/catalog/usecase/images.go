package usecase

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	imagedomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

func (u *UseCase) lockAndCheckGallery(ctx context.Context, current []domain.ProductImage, update Field[[]uuid.UUID], explicitActivation, resultingActive bool) ([]uuid.UUID, bool, error) {
	if !update.Present && !explicitActivation {
		return nil, false, nil
	}
	old := make([]uuid.UUID, len(current))
	for i, image := range current {
		old[i] = image.ImageID
	}
	next := old
	changed := false
	if update.Present {
		next = *update.Value
		changed = !slices.Equal(old, next)
		for i, image := range current {
			if image.SortOrder != int32(i) {
				changed = true
				break
			}
		}
	}
	if resultingActive && len(next) == 0 {
		return nil, false, ErrPublicationRequirements
	}
	if explicitActivation {
		if _, err := domain.NewGallery(next); err != nil {
			return nil, false, ErrPublicationRequirements
		}
	}
	sameMembership := len(old) == len(next) && !slices.ContainsFunc(old, func(id uuid.UUID) bool {
		return !slices.Contains(next, id)
	})
	// A pure reorder cannot introduce references and is serialized by the product lock.
	if explicitActivation || !sameMembership {
		affected := slices.Clone(old)
		for _, id := range next {
			if !slices.Contains(old, id) {
				affected = append(affected, id)
			}
		}
		if err := u.images.LockPublicAttachments(ctx, affected, next); err != nil {
			return nil, false, err
		}
	}
	return next, changed, nil
}

type ImagePage struct {
	Items         []imagedomain.PublicImageEntry
	Offset, Limit int
	HasMore       bool
}

func (u *UseCase) ListAdminImages(ctx context.Context, unusedOnly bool, offset int, limit *int) (ImagePage, error) {
	filter, err := listFilter(ProductListFilter{Offset: offset, Limit: limit})
	if err != nil {
		return ImagePage{}, err
	}
	items, err := u.images.ListPublicReady(ctx, unusedOnly, offset, filter.Limit+1)
	if err != nil {
		return ImagePage{}, err
	}
	more := len(items) > filter.Limit
	if more {
		items = items[:filter.Limit]
	}
	return ImagePage{Items: items, Offset: offset, Limit: filter.Limit, HasMore: more}, nil
}

func (u *UseCase) DeleteAdminImage(ctx context.Context, id uuid.UUID) error {
	return u.images.DeletePublicReady(ctx, id)
}
