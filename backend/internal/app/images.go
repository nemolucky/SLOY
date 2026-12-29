package app

import (
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
)

func newImages(cfg config.Config, deps *shared.Shared) (*usecase.UseCase, error) {
	processor, err := processing.New(cfg.Images)
	if err != nil {
		return nil, err
	}
	objects, err := storage.NewS3(deps.Minio, cfg.S3.Bucket, cfg.S3.OperationTimeout)
	if err != nil {
		return nil, err
	}
	return usecase.New(repository.NewPostgres(deps.Postgres), objects, processor), nil
}
