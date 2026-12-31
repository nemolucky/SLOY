package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
)

type cleanupFixture struct {
	usecase.ImageRepository
	usecase.ObjectStorage
	deleteErr, confirmErr  error
	deletes, confirmations int
	confirmed              bool
}

func (f *cleanupFixture) CheckObjectCleanup(context.Context, uuid.UUID) (string, error) {
	if f.confirmed {
		return "", nil
	}
	return "images/example", nil
}

func (f *cleanupFixture) Delete(context.Context, string) error {
	f.deletes++
	return f.deleteErr
}

func (f *cleanupFixture) ConfirmObjectDeleted(context.Context, uuid.UUID) (bool, error) {
	f.confirmations++
	return false, f.confirmErr
}

func TestCleanupRecovery(t *testing.T) {
	failure := errors.New("failure")
	id := uuid.New()
	t.Run("S3 failure skips confirmation", func(t *testing.T) {
		f := &cleanupFixture{deleteErr: failure}
		changed, err := usecase.New(f, f, nil, nil).CleanupObject(t.Context(), id)
		if changed || !errors.Is(err, failure) || f.deletes != 1 || f.confirmations != 0 {
			t.Fatalf("unexpected cleanup result: %v %v %+v", changed, err, f)
		}
	})
	t.Run("PostgreSQL response lost", func(t *testing.T) {
		f := &cleanupFixture{confirmErr: failure}
		service := usecase.New(f, f, nil, nil)
		changed, err := service.CleanupObject(t.Context(), id)
		if changed || !errors.Is(err, failure) || f.deletes != 1 || f.confirmations != 1 {
			t.Fatalf("unexpected cleanup result: %v %v %+v", changed, err, f)
		}
		// The database committed confirmation but the client lost its response.
		f.confirmed = true
		changed, err = service.CleanupObject(t.Context(), id)
		if changed || err != nil || f.deletes != 1 || f.confirmations != 1 {
			t.Fatalf("confirmed object was retried: %v %v %+v", changed, err, f)
		}
	})
}
