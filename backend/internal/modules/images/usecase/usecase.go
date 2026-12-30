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
	tx        TransactionManager
}

func New(images ImageRepository, objects ObjectStorage, processor ImageProcessor, tx TransactionManager) *UseCase {
	return &UseCase{images: images, objects: objects, processor: processor, tx: tx}
}

func (u *UseCase) getPublicMetadata(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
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

// PublicImage contains the verified metadata needed to serve the stream.
type PublicImage struct {
	Body        io.ReadCloser
	ContentType string
	SizeBytes   int64
}

// OpenPublic transfers ownership of Body to the caller on success.
// On error it closes any stream opened by storage.
func (u *UseCase) OpenPublic(ctx context.Context, id uuid.UUID) (PublicImage, error) {
	image, err := u.getPublicMetadata(ctx, id)
	if err != nil {
		return PublicImage{}, err
	}
	stream, metadata, err := u.objects.Get(ctx, image.ObjectKey)
	if err == nil {
		if stream != nil && metadata.SizeBytes == *image.SizeBytes && metadata.ContentType == *image.ContentType {
			return PublicImage{Body: stream, ContentType: metadata.ContentType, SizeBytes: metadata.SizeBytes}, nil
		}
		err = ErrObjectMetadataMismatch
	}
	if stream != nil {
		err = errors.Join(err, stream.Close())
	}
	return PublicImage{}, fmt.Errorf("open image: %w", err)
}

// Delete is an internal logical deletion. Ready images require the shared Catalog/Chat locking protocol.
func (u *UseCase) Delete(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
	if id == uuid.Nil {
		return nil, domain.ErrInvalidImage
	}
	image, _, err := u.images.MarkPendingDeleted(ctx, id)
	return image, err
}
