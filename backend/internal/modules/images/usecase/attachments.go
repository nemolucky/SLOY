package usecase

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

// LockPublicAttachments locks the union of affected IDs in the caller's
// transaction. Only retained and new references need valid public metadata.
func (u *UseCase) LockPublicAttachments(ctx context.Context, affected, retained []uuid.UUID) error {
	images, err := u.images.LockImages(ctx, affected)
	if err != nil {
		return err
	}
	for _, image := range images {
		if slices.Contains(retained, image.ID) {
			if err := validatePublicReady(image); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePublicReady(image domain.Image) error {
	if image.Visibility != domain.VisibilityPublic {
		return domain.ErrImageNotFound
	}
	if image.Status != domain.StatusReady || !image.UploadCompleted {
		return domain.ErrImageNotReady
	}
	return image.Validate()
}

func (u *UseCase) DeletePublicReady(ctx context.Context, id uuid.UUID) error {
	if id == uuid.Nil {
		return domain.ErrInvalidImage
	}
	if err := postgres.RequireNoTransaction(ctx); err != nil {
		return err
	}
	return u.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := u.images.SetReadCommitted(ctx); err != nil {
			return err
		}
		images, err := u.images.LockImages(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		image := images[0]
		if image.Visibility == domain.VisibilityPublic && image.Status == domain.StatusDeleted {
			linked, err := u.images.HasReferences(ctx, id)
			if err != nil {
				return err
			}
			if linked {
				return domain.ErrImageReferenced
			}
			return nil
		}
		if err := validatePublicReady(image); err != nil {
			return err
		}
		return u.images.MarkUnreferencedReadyDeleted(ctx, id)
	})
}

func (u *UseCase) ListPublicReady(ctx context.Context, unusedOnly bool, offset, limit int) ([]domain.PublicImageEntry, error) {
	if offset < 0 || offset > 10000 || limit < 1 || limit > 101 {
		return nil, domain.ErrInvalidImage
	}
	return u.images.ListPublicReady(ctx, unusedOnly, offset, limit)
}
