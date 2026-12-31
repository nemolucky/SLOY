package usecase

import (
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
)

type TransactionManager interface {
	WithTx(context.Context, func(context.Context) error) error
}

type ImageRepository interface {
	SetReadCommitted(context.Context) error
	LockImages(context.Context, []uuid.UUID) ([]domain.Image, error)
	HasReferences(context.Context, uuid.UUID) (bool, error)
	MarkUnreferencedReadyDeleted(context.Context, uuid.UUID) error
	ListPublicReady(context.Context, bool, int, int) ([]domain.PublicImageEntry, error)
	CheckObjectCleanup(context.Context, uuid.UUID) (string, error)
	ConfirmObjectDeleted(context.Context, uuid.UUID) (bool, error)
	CreatePending(ctx context.Context, id, uploadedBy uuid.UUID, objectKey string, visibility domain.Visibility) (*domain.Image, error)
	GetByID(context.Context, uuid.UUID) (*domain.Image, error)
	MarkReady(context.Context, uuid.UUID, string, int64) (*domain.Image, error)
	MarkPendingDeleted(context.Context, uuid.UUID) (*domain.Image, bool, error)
}

type ObjectStorage interface {
	Put(context.Context, string, io.Reader, int64, string) error
	Get(context.Context, string) (io.ReadCloser, storage.Metadata, error)
	Delete(context.Context, string) error
}

type ImageProcessor interface {
	ProcessAndUse(context.Context, io.Reader, func(processing.Result) error) error
}
