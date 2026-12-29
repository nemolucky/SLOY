package shared

import (
	"context"
	"errors"
)

func (s *Shared) Ready(ctx context.Context, bucket string) error {
	if err := s.Postgres.Ping(ctx); err != nil {
		return err
	}
	if err := s.Redis.Ping(ctx).Err(); err != nil {
		return err
	}
	exists, err := s.Minio.BucketExists(ctx, bucket)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("s3 bucket unavailable")
	}
	return nil
}
