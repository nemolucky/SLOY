package worker_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/worker"
)

type queue struct {
	first, second    uuid.UUID
	calls, processed int
	nextCursor       *usecase.AnonymizationCandidate
	cancel           context.CancelFunc
}

func (q *queue) ListPending(_ context.Context, now time.Time, _ int, after *usecase.AnonymizationCandidate) ([]usecase.AnonymizationCandidate, error) {
	q.calls++
	if q.calls == 1 {
		return []usecase.AnonymizationCandidate{{ID: q.first, DeletedAt: now.Add(-time.Hour)}}, nil
	}
	q.nextCursor = after
	return []usecase.AnonymizationCandidate{{ID: q.second, DeletedAt: now}}, nil
}

func (q *queue) AnonymizeAccount(_ context.Context, id uuid.UUID, _ time.Time) (bool, error) {
	q.processed++
	if id == q.first {
		return false, errors.New("fixture failure")
	}
	q.cancel()
	return true, nil
}

func TestWorkerAdvancesAfterFailureAndStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	q := &queue{first: uuid.New(), second: uuid.New(), cancel: cancel}
	w := worker.NewAnonymization(q, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Millisecond, 1)
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if q.calls != 2 || q.processed != 2 || q.nextCursor == nil || q.nextCursor.ID != q.first {
		t.Fatal("worker did not advance to the next candidate")
	}
}
