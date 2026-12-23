package shared

import (
	miniogo "github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/minio"
)

func newMinio(cfg config.S3Config) (*miniogo.Client, error) {
	return minio.New(minio.Config{
		Endpoint:  cfg.Endpoint,
		AccessKey: cfg.AccessKey,
		SecretKey: cfg.SecretKey,
		TLS:       cfg.TLS,
	})
}
