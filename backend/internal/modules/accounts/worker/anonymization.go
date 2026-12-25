package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
)

type Accounts interface {
	ListPending(context.Context, time.Time, int, *usecase.AnonymizationCandidate) ([]usecase.AnonymizationCandidate, error)
	AnonymizeAccount(context.Context, uuid.UUID, time.Time) (bool, error)
}

type Anonymization struct {
	accounts  Accounts
	log       *slog.Logger
	interval  time.Duration
	batchSize int
}

func NewAnonymization(accounts Accounts, log *slog.Logger, interval time.Duration, batchSize int) *Anonymization {
	return &Anonymization{accounts: accounts, log: log, interval: interval, batchSize: batchSize}
}

func (w *Anonymization) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	var after *usecase.AnonymizationCandidate
	for ctx.Err() == nil {
		after = w.processBatch(ctx, after)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func (w *Anonymization) processBatch(ctx context.Context, after *usecase.AnonymizationCandidate) *usecase.AnonymizationCandidate {
	started := time.Now()
	processed, succeeded, failed, cleanupFailed := 0, 0, 0, 0
	w.log.InfoContext(ctx, "account anonymization batch started")
	defer func() {
		w.log.InfoContext(ctx, "account anonymization batch finished", "processed", processed,
			"succeeded", succeeded, "errors", failed, "cleanup_errors", cleanupFailed, "duration", time.Since(started))
	}()

	candidates, err := w.accounts.ListPending(ctx, started.UTC(), w.batchSize, after)
	if err != nil {
		failed++
		return after
	}
	for i := range candidates {
		if ctx.Err() != nil {
			return after
		}
		candidate := &candidates[i]
		changed, err := w.accounts.AnonymizeAccount(ctx, candidate.ID, time.Now().UTC())
		processed++
		if changed {
			succeeded++
		}
		if err != nil {
			failed++
			if changed {
				cleanupFailed++
			}
		}
		after = candidate
	}
	if len(candidates) < w.batchSize {
		return nil
	}
	return after
}
