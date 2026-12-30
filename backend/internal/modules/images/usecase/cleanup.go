package usecase

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// CleanupObject deletes only an object whose completed upload and terminal status were verified.
func (u *UseCase) CleanupObject(ctx context.Context, id uuid.UUID) (bool, error) {
	key, err := u.images.CheckObjectCleanup(ctx, id)
	if err != nil || key == "" {
		return false, err
	}
	if err := u.objects.Delete(ctx, key); err != nil {
		return false, fmt.Errorf("delete image object: %w", err)
	}
	return u.images.ConfirmObjectDeleted(ctx, id)
}
