package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
)

type testCleanup struct {
	Candidates
	ObjectCleanup
	list         func(context.Context, *repository.CleanupCursor) ([]domain.Image, error)
	listMetadata func()
	run          func(context.Context, uuid.UUID) (bool, error)
}

func (f testCleanup) ListStalePending(context.Context, time.Time, int) ([]domain.Image, error) {
	return nil, nil
}
func (f testCleanup) ListMetadataToPurge(context.Context, time.Time, *repository.CleanupCursor, int) ([]domain.Image, error) {
	if f.listMetadata != nil {
		f.listMetadata()
	}
	return nil, nil
}
func (f testCleanup) ListObjectsToDelete(ctx context.Context, after *repository.CleanupCursor, _ int) ([]domain.Image, error) {
	return f.list(ctx, after)
}
func (f testCleanup) CleanupObject(ctx context.Context, id uuid.UUID) (bool, error) {
	return f.run(ctx, id)
}

func TestFailureAdvancesCursor(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	at := time.Now()
	var visited []uuid.UUID
	f := testCleanup{
		list: func(_ context.Context, after *repository.CleanupCursor) ([]domain.Image, error) {
			if after == nil {
				return []domain.Image{{ID: first, DeletedAt: &at}}, nil
			}
			if after.ID != first || !after.At.Equal(at) {
				t.Fatalf("unexpected cursor: %v", after)
			}
			return []domain.Image{{ID: second, DeletedAt: &at}}, nil
		},
		run: func(_ context.Context, id uuid.UUID) (bool, error) {
			visited = append(visited, id)
			if id == first {
				return false, errors.New("S3 failed")
			}
			return true, nil
		},
	}
	w := NewCleanup(f, f, slog.New(slog.NewTextHandler(io.Discard, nil)), config.ImagesCleanupConfig{BatchSize: 1}, time.Second)
	after, _ := w.batch(t.Context(), nil, nil)
	w.batch(t.Context(), after, nil)
	if len(visited) != 2 || visited[0] != first || visited[1] != second {
		t.Fatalf("unexpected processing order: %v", visited)
	}
}

func TestCleanupStopsWhileDeleting(t *testing.T) {
	at := time.Now()
	started, done := make(chan struct{}), make(chan struct{})
	f := testCleanup{
		list: func(context.Context, *repository.CleanupCursor) ([]domain.Image, error) {
			return []domain.Image{{ID: uuid.New(), DeletedAt: &at}}, nil
		},
		run: func(ctx context.Context, _ uuid.UUID) (bool, error) {
			close(started)
			<-ctx.Done()
			return false, ctx.Err()
		},
	}
	w := NewCleanup(f, f, slog.New(slog.NewTextHandler(io.Discard, nil)), config.ImagesCleanupConfig{BatchSize: 1, Interval: time.Hour}, time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { defer close(done); w.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("cleanup did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cleanup did not stop on cancellation")
	}
}

func TestCleanupCancellationBetweenPhases(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	at, id := time.Now(), uuid.New()
	metadata := &repository.CleanupCursor{At: at, ID: uuid.New()}
	f := testCleanup{
		list: func(context.Context, *repository.CleanupCursor) ([]domain.Image, error) {
			return []domain.Image{{ID: id, DeletedAt: &at}}, nil
		},
		run: func(context.Context, uuid.UUID) (bool, error) {
			cancel()
			return false, context.Canceled
		},
		listMetadata: func() { t.Fatal("metadata phase started after cancellation") },
	}
	w := NewCleanup(f, f, slog.New(slog.NewTextHandler(io.Discard, nil)), config.ImagesCleanupConfig{BatchSize: 1}, time.Second)
	objects, nextMetadata := w.batch(ctx, nil, metadata)
	if objects == nil || objects.ID != id || !objects.At.Equal(at) || nextMetadata != metadata {
		t.Fatalf("unexpected cursors: objects=%+v metadata=%+v", objects, nextMetadata)
	}
}
