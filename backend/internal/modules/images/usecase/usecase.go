package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

var ErrObjectMetadataMismatch = errors.New("image object metadata mismatch")

type UseCase struct {
	images    ImageRepository
	objects   ObjectStorage
	processor ImageProcessor
}

func New(images ImageRepository, objects ObjectStorage, processor ImageProcessor) *UseCase {
	return &UseCase{images: images, objects: objects, processor: processor}
}

func (u *UseCase) GetPublicMetadata(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
	if id == uuid.Nil {
		return nil, domain.ErrInvalidImage
	}
	image, err := u.images.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if image.Status != domain.StatusReady || image.Visibility != domain.VisibilityPublic {
		return nil, domain.ErrImageNotFound
	}
	if err := image.Validate(); err != nil {
		return nil, err
	}
	return image, nil
}

// OpenPublic returns a stream owned by the caller.
func (u *UseCase) OpenPublic(ctx context.Context, id uuid.UUID) (*domain.Image, io.ReadCloser, error) {
	image, err := u.GetPublicMetadata(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	stream, metadata, err := u.objects.Get(ctx, image.ObjectKey)
	if err == nil && (stream == nil || metadata.SizeBytes != *image.SizeBytes || metadata.ContentType != *image.ContentType) {
		err = ErrObjectMetadataMismatch
	}
	if err != nil {
		if stream != nil {
			err = errors.Join(err, stream.Close())
		}
		return nil, nil, fmt.Errorf("open image: %w", err)
	}
	return image, stream, nil
}

// Delete is an internal logical deletion. Ready images require the shared Catalog/Chat locking protocol.
func (u *UseCase) Delete(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
	if id == uuid.Nil {
		return nil, domain.ErrInvalidImage
	}
	image, _, err := u.images.MarkPendingDeleted(ctx, id)
	return image, err
}
