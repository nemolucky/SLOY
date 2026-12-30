package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

const cleanupTimeout = 5 * time.Second

func (u *UseCase) Upload(ctx context.Context, accountID uuid.UUID, visibility domain.Visibility, input io.Reader) (*domain.Image, error) {
	if accountID == uuid.Nil || !visibility.IsValid() || input == nil {
		return nil, domain.ErrInvalidImage
	}
	if err := postgres.RequireNoTransaction(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var image *domain.Image
	err := u.processor.ProcessAndUse(ctx, input, func(processed processing.Result) error {
		var err error
		image, err = u.uploadProcessed(ctx, accountID, visibility, processed)
		return err
	})
	return image, err
}

func (u *UseCase) uploadProcessed(ctx context.Context, accountID uuid.UUID, visibility domain.Visibility, processed processing.Result) (*domain.Image, error) {
	if err := domain.ValidateReadyMetadata(processed.ContentType, processed.SizeBytes); err != nil {
		return nil, err
	}
	if processed.SizeBytes != int64(len(processed.Data)) {
		return nil, domain.ErrInvalidImage
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate image ID: %w", err)
	}
	key := "images/" + id.String()
	if _, err := u.images.CreatePending(ctx, id, accountID, key, visibility); err != nil {
		return nil, fmt.Errorf("create pending image: %w", err)
	}
	if err := u.objects.Put(ctx, key, bytes.NewReader(processed.Data), processed.SizeBytes, processed.ContentType); err != nil {
		return nil, u.compensateFailedPut(ctx, id, key, fmt.Errorf("put image object: %w", err))
	}
	image, err := u.images.MarkReady(ctx, id, processed.ContentType, processed.SizeBytes)
	if err != nil {
		return nil, u.reconcileFailedMarkReady(ctx, id, key, fmt.Errorf("mark image ready: %w", err))
	}
	return image, nil
}

func (u *UseCase) compensateFailedPut(ctx context.Context, id uuid.UUID, key string, original error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	return u.deletePendingObject(cleanup, id, key, original)
}

func (u *UseCase) reconcileFailedMarkReady(ctx context.Context, id uuid.UUID, key string, original error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()

	// A failed response may follow a committed ready transition.
	image, err := u.images.GetByID(cleanup, id)
	if err != nil {
		return compensationFailed(cleanup, id, "reconcile status", original, err)
	}
	if image.Status != domain.StatusPending || image.ObjectKey != key {
		return original
	}
	return u.deletePendingObject(cleanup, id, key, original)
}

func (u *UseCase) deletePendingObject(cleanup context.Context, id uuid.UUID, key string, original error) error {
	deleted, changed, err := u.images.MarkPendingDeleted(cleanup, id)
	if err != nil {
		return compensationFailed(cleanup, id, "mark deleted", original, err)
	}
	if !changed {
		return original
	}
	if deleted.Status != domain.StatusDeleted || deleted.ObjectKey != key {
		return compensationFailed(cleanup, id, "verify transition", original, domain.ErrInvalidImageTransition)
	}
	if err := u.objects.Delete(cleanup, key); err != nil {
		return compensationFailed(cleanup, id, "remove object", original, err)
	}
	return original
}

func compensationFailed(ctx context.Context, id uuid.UUID, stage string, original, failure error) error {
	slog.WarnContext(ctx, "image upload compensation failed", "image_id", id, "stage", stage)
	return errors.Join(original, fmt.Errorf("image compensation %s: %w", stage, failure))
}
