package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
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
	processed, err := u.processor.Process(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("process image: %w", err)
	}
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
		return nil, u.compensate(ctx, id, key, fmt.Errorf("put image object: %w", err), false)
	}
	image, err := u.images.MarkReady(ctx, id, processed.ContentType, processed.SizeBytes)
	if err != nil {
		return nil, u.compensate(ctx, id, key, fmt.Errorf("mark image ready: %w", err), true)
	}
	return image, nil
}

func (u *UseCase) compensate(ctx context.Context, id uuid.UUID, key string, original error, checkState bool) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if checkState {
		image, err := u.images.GetByID(cleanup, id)
		if err != nil {
			return errors.Join(original, fmt.Errorf("reconcile image status: %w", err))
		}
		if image.Status != domain.StatusPending || image.ObjectKey != key {
			return original
		}
	}
	deleted, changed, err := u.images.MarkPendingDeleted(cleanup, id)
	if err != nil {
		return errors.Join(original, fmt.Errorf("mark failed upload deleted: %w", err))
	}
	if !changed {
		return original
	}
	if deleted.Status != domain.StatusDeleted || deleted.ObjectKey != key {
		return errors.Join(original, domain.ErrInvalidImageTransition)
	}
	if err := u.objects.Delete(cleanup, key); err != nil {
		return errors.Join(original, fmt.Errorf("remove failed upload object: %w", err))
	}
	return original
}
