package shared

import (
	"context"
	"errors"
	miniogo "github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/minio"
)

func newMinio(ctx context.Context, cfg config.S3Config) (*miniogo.Client, error) {
	client, err := minio.New(minio.Config{
		Endpoint:  cfg.Endpoint,
		AccessKey: cfg.AccessKey,
		SecretKey: cfg.SecretKey,
		TLS:       cfg.TLS,
	})
	if err != nil {
		return nil, err
	}
	if cfg.OperationTimeout <= 0 {
		return nil, errors.New("S3_OPERATION_TIMEOUT must be positive")
	}
	operationCtx, cancel := context.WithTimeout(ctx, cfg.OperationTimeout)
	defer cancel()
	if err := minio.EnsureBucket(operationCtx, client, cfg.Bucket, cfg.AutoCreateBucket); err != nil {
		return nil, err
	}
	return client, nil
}
