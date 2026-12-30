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

type cleanupCount struct {
	processed int
	changed   int
}

func (w *Cleanup) batch(ctx context.Context, objects, metadata *repository.CleanupCursor) (*repository.CleanupCursor, *repository.CleanupCursor) {
	start := time.Now()
	stale := w.sampleStalePending(ctx, start.Add(-w.settings.PendingTTL))
	var objectCount, metadataCount cleanupCount
	if ctx.Err() == nil {
		objects, objectCount = w.cleanupObjects(ctx, objects)
	}
	if ctx.Err() == nil {
		metadata, metadataCount = w.purgeMetadata(ctx, start.Add(-w.settings.DeletedRetention), metadata)
	}

	w.log.InfoContext(ctx, "image cleanup batch finished",
		"processed", objectCount.processed+metadataCount.processed,
		"objects_confirmed", objectCount.changed, "metadata_purged", metadataCount.changed,
		"stale_pending_sample", stale, "duration", time.Since(start))
	return objects, metadata
}

func (w *Cleanup) sampleStalePending(ctx context.Context, cutoff time.Time) int {
	op, cancel := context.WithTimeout(ctx, w.timeout)
	pending, err := w.repository.ListStalePending(op, cutoff, w.settings.BatchSize)
	cancel()
	if err != nil {
		w.failed(ctx, "list stale pending", uuid.Nil)
		return 0
	}
	return len(pending)
}

func (w *Cleanup) cleanupObjects(ctx context.Context, after *repository.CleanupCursor) (*repository.CleanupCursor, cleanupCount) {
	op, cancel := context.WithTimeout(ctx, w.timeout)
	candidates, err := w.repository.ListObjectsToDelete(op, after, w.settings.BatchSize)
	cancel()
	var count cleanupCount
	if err != nil {
		w.failed(ctx, "list objects", uuid.Nil)
		return after, count
	}
	for _, image := range candidates {
		if ctx.Err() != nil {
			return after, count
		}
		op, cancel := context.WithTimeout(ctx, w.timeout)
		changed, err := w.images.CleanupObject(op, image.ID)
		cancel()
		count.processed++
		if changed {
			count.changed++
		}
		if err != nil {
			w.failed(ctx, "cleanup object", image.ID)
		}
		// Retry failures on the next traversal so they cannot block later rows.
		after = &repository.CleanupCursor{At: *image.DeletedAt, ID: image.ID}
	}
	if len(candidates) < w.settings.BatchSize {
		after = nil
	}
	return after, count
}

func (w *Cleanup) purgeMetadata(ctx context.Context, cutoff time.Time, after *repository.CleanupCursor) (*repository.CleanupCursor, cleanupCount) {
	op, cancel := context.WithTimeout(ctx, w.timeout)
	candidates, err := w.repository.ListMetadataToPurge(op, cutoff, after, w.settings.BatchSize)
	cancel()
	var count cleanupCount
	if err != nil {
		w.failed(ctx, "list metadata", uuid.Nil)
		return after, count
	}
	for _, image := range candidates {
		if ctx.Err() != nil {
			return after, count
		}
		op, cancel := context.WithTimeout(ctx, w.timeout)
		changed, err := w.repository.PurgeMetadata(op, image.ID, cutoff)
		cancel()
		count.processed++
		if changed {
			count.changed++
		}
		if err != nil {
			w.failed(ctx, "purge metadata", image.ID)
		}
		// Advance even on failure, just as in the object traversal.
		after = &repository.CleanupCursor{At: *image.ObjectDeletedAt, ID: image.ID}
	}
	if len(candidates) < w.settings.BatchSize {
		after = nil
	}
	return after, count
}

func (w *Cleanup) failed(ctx context.Context, operation string, id uuid.UUID) {
	if ctx.Err() == nil {
		w.log.WarnContext(ctx, "image cleanup operation failed", "operation", operation, "image_id", id)
	}
}
