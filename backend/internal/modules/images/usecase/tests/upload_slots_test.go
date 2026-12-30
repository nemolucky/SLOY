package usecase_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
)

type slowUploadStorage struct {
	usecase.ObjectStorage
	putStarted, deleteStarted chan struct{}
	putDone, deleteDone       chan struct{}
	failure                   error
}

func (s slowUploadStorage) Put(ctx context.Context, _ string, reader io.Reader, _ int64, _ string) error {
	// Capture the already encoded reader until the simulated storage call returns.
	close(s.putStarted)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.putDone:
		if _, err := io.Copy(io.Discard, reader); err != nil {
			return err
		}
		return s.failure
	}
}

func (s slowUploadStorage) Delete(ctx context.Context, _ string) error {
	close(s.deleteStarted)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.deleteDone:
		return nil
	}
}

type readProbe struct{ called bool }

func (r *readProbe) Read([]byte) (int, error) { r.called = true; return 0, io.EOF }

type slotRepo struct {
	usecase.ImageRepository
	image domain.Image
}

func (r *slotRepo) CreatePending(_ context.Context, id, owner uuid.UUID, key string, v domain.Visibility) (*domain.Image, error) {
	r.image = domain.Image{ID: id, UploadedBy: owner, ObjectKey: key, Visibility: v, Status: domain.StatusPending}
	return &r.image, nil
}
func (r *slotRepo) MarkPendingDeleted(context.Context, uuid.UUID) (*domain.Image, bool, error) {
	r.image.Status = domain.StatusDeleted
	return &r.image, true, nil
}

func TestUploadSlotSpansPutAndCompensation(t *testing.T) {
	p, err := processing.New(config.ImagesConfig{MaxSizeBytes: 4096, MaxOutputSizeBytes: 4096, MaxWidth: 2, MaxHeight: 2, MaxPixels: 4, JPEGQuality: 85, MaxConcurrentProcessing: 1})
	if err != nil {
		t.Fatal(err)
	}
	var src bytes.Buffer
	if err := png.Encode(&src, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	slots := slowUploadStorage{putStarted: make(chan struct{}), deleteStarted: make(chan struct{}), putDone: make(chan struct{}), deleteDone: make(chan struct{}), failure: errors.New("slow S3 failed")}
	svc := usecase.New(&slotRepo{}, slots, p, nil)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _, err := svc.Upload(ctx, uuid.New(), domain.VisibilityPublic, &src); done <- err }()
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("operation did not start")
		}
	}
	assertQueued := func() {
		t.Helper()
		probe := &readProbe{}
		waiting, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
		defer cancel()
		_, err := svc.Upload(waiting, uuid.New(), domain.VisibilityPublic, probe)
		if !errors.Is(err, context.DeadlineExceeded) || probe.called {
			t.Fatalf("waiting upload read or did not cancel: %v", err)
		}
	}
	wait(slots.putStarted)
	assertQueued()
	close(slots.putDone)
	wait(slots.deleteStarted)
	assertQueued()
	close(slots.deleteDone)
	select {
	case err := <-done:
		if !errors.Is(err, slots.failure) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upload did not finish")
	}
	probe := &readProbe{}
	if _, err := svc.Upload(ctx, uuid.New(), domain.VisibilityPublic, probe); !errors.Is(err, processing.ErrInvalidImage) || !probe.called {
		t.Fatalf("slot was not released: %v", err)
	}
}
