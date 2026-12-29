package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
)

type Candidates interface {
	ListStalePending(context.Context, time.Time, int) ([]domain.Image, error)
	ListObjectsToDelete(context.Context, *repository.CleanupCursor, int) ([]domain.Image, error)
	ListMetadataToPurge(context.Context, time.Time, *repository.CleanupCursor, int) ([]domain.Image, error)
	PurgeMetadata(context.Context, uuid.UUID, time.Time) (bool, error)
}

type ObjectCleanup interface {
	CleanupObject(context.Context, uuid.UUID) (bool, error)
}

type Cleanup struct {
	repository Candidates
	images     ObjectCleanup
	log        *slog.Logger
	settings   config.ImagesCleanupConfig
	timeout    time.Duration
}

func NewCleanup(repo Candidates, images ObjectCleanup, log *slog.Logger, cfg config.ImagesCleanupConfig, timeout time.Duration) *Cleanup {
	return &Cleanup{repository: repo, images: images, log: log, settings: cfg, timeout: timeout}
}

func (w *Cleanup) Run(ctx context.Context) {
	ticker := time.NewTicker(w.settings.Interval)
	defer ticker.Stop()
	var objects, metadata *repository.CleanupCursor
	for ctx.Err() == nil {
		objects, metadata = w.batch(ctx, objects, metadata)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *Cleanup) batch(ctx context.Context, objects, metadata *repository.CleanupCursor) (*repository.CleanupCursor, *repository.CleanupCursor) {
	start := time.Now()
	processed, removed, purged, stale := 0, 0, 0, 0
	defer func() {
		w.log.InfoContext(ctx, "image cleanup batch finished", "processed", processed, "objects_confirmed", removed, "metadata_purged", purged, "stale_pending_sample", stale, "duration", time.Since(start))
	}()
	op, cancel := context.WithTimeout(ctx, w.timeout)
	pending, err := w.repository.ListStalePending(op, start.Add(-w.settings.PendingTTL), w.settings.BatchSize)
	cancel()
	if err != nil {
		w.failed(ctx, "list stale pending", uuid.Nil)
	} else {
		stale = len(pending)
	}

	op, cancel = context.WithTimeout(ctx, w.timeout)
	candidates, err := w.repository.ListObjectsToDelete(op, objects, w.settings.BatchSize)
	cancel()
	if err != nil {
		w.failed(ctx, "list objects", uuid.Nil)
	} else {
		for _, image := range candidates {
			if ctx.Err() != nil {
				return objects, metadata
			}
			op, cancel = context.WithTimeout(ctx, w.timeout)
			changed, err := w.images.CleanupObject(op, image.ID)
			cancel()
			processed++
			if changed {
				removed++
			}
			if err != nil {
				w.failed(ctx, "cleanup object", image.ID)
			}
			objects = &repository.CleanupCursor{At: *image.DeletedAt, ID: image.ID}
		}
		if len(candidates) < w.settings.BatchSize {
			objects = nil
		}
	}

	cutoff := start.Add(-w.settings.DeletedRetention)
	op, cancel = context.WithTimeout(ctx, w.timeout)
	candidates, err = w.repository.ListMetadataToPurge(op, cutoff, metadata, w.settings.BatchSize)
	cancel()
	if err != nil {
		w.failed(ctx, "list metadata", uuid.Nil)
	} else {
		for _, image := range candidates {
			if ctx.Err() != nil {
				return objects, metadata
			}
			op, cancel = context.WithTimeout(ctx, w.timeout)
			changed, err := w.repository.PurgeMetadata(op, image.ID, cutoff)
			cancel()
			processed++
			if changed {
				purged++
			}
			if err != nil {
				w.failed(ctx, "purge metadata", image.ID)
			}
			metadata = &repository.CleanupCursor{At: *image.ObjectDeletedAt, ID: image.ID}
		}
		if len(candidates) < w.settings.BatchSize {
			metadata = nil
		}
	}
	return objects, metadata
}

func (w *Cleanup) failed(ctx context.Context, operation string, id uuid.UUID) {
	if ctx.Err() == nil {
		w.log.WarnContext(ctx, "image cleanup operation failed", "operation", operation, "image_id", id)
	}
}
