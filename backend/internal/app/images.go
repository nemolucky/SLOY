package app

import (
	"context"
	"log/slog"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/worker"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func newImages(cfg config.Config, deps *shared.Shared) (*usecase.UseCase, *repository.Postgres, error) {
	processor, err := processing.New(cfg.Images)
	if err != nil {
		return nil, nil, err
	}
	objects, err := storage.NewS3(deps.Minio, cfg.S3.Bucket, cfg.S3.OperationTimeout)
	if err != nil {
		return nil, nil, err
	}
	repo := repository.NewPostgres(deps.Postgres)
	return usecase.New(repo, objects, processor, postgres.NewRootTxManager(deps.Postgres)), repo, nil
}

func startImagesCleanup(ctx context.Context, cfg config.Config, images *usecase.UseCase, repo *repository.Postgres, log *slog.Logger) func() {
	if !cfg.ImagesCleanup.Enabled {
		return func() {}
	}
	job := worker.NewCleanup(repo, images, log, cfg.ImagesCleanup, cfg.S3.OperationTimeout)
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		job.Run(workerCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}
