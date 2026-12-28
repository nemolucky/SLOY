package minio

import (
	"context"
	"errors"
	"fmt"

	"github.com/minio/minio-go/v7"
)

var ErrBucketMissing = errors.New("s3 bucket does not exist")

// EnsureBucket verifies access and optionally creates a private bucket.
func EnsureBucket(ctx context.Context, client *minio.Client, bucket string, autoCreate bool) error {
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return bucketError(ctx, "check bucket", err)
	}
	if exists {
		return nil
	}
	if !autoCreate {
		return ErrBucketMissing
	}

	if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		switch minio.ToErrorResponse(err).Code {
		case "BucketAlreadyOwnedByYou", "BucketAlreadyExists":
			// A concurrent startup may have created the bucket. Verify access below.
		default:
			return bucketError(ctx, "create bucket", err)
		}
	}
	exists, err = client.BucketExists(ctx, bucket)
	if err != nil {
		return bucketError(ctx, "verify bucket", err)
	}
	if !exists {
		return ErrBucketMissing
	}
	return nil
}

func bucketError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("s3: %s: %w", operation, ctx.Err())
	}
	switch minio.ToErrorResponse(err).Code {
	case "AccessDenied", "Forbidden", "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidToken":
		return fmt.Errorf("s3: %s: access denied", operation)
	default:
		// SDK errors may include a remote response or a URL. Keep startup errors safe to log.
		return fmt.Errorf("s3: %s: request failed", operation)
	}
}
