package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/s3utils"
)

type Metadata struct {
	SizeBytes   int64
	ContentType string
}

type S3 struct {
	client  *minio.Client
	bucket  string
	timeout time.Duration
}

func NewS3(client *minio.Client, bucket string, timeout time.Duration) (*S3, error) {
	if client == nil || timeout <= 0 || s3utils.CheckValidBucketNameStrict(bucket) != nil {
		return nil, fmt.Errorf("s3 setup: %w", ErrInvalidArgument)
	}
	return &S3{client: client, bucket: bucket, timeout: timeout}, nil
}

func (s *S3) Put(ctx context.Context, key string, body io.Reader, sizeBytes int64, contentType string) error {
	_, _, mimeErr := mime.ParseMediaType(contentType)
	if !validKey(key) || body == nil || sizeBytes < 0 || mimeErr != nil || strings.IndexFunc(contentType, unicode.IsControl) >= 0 {
		return fmt.Errorf("s3 put: %w", ErrInvalidArgument)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	_, err := s.client.PutObject(ctx, s.bucket, key, body, sizeBytes, minio.PutObjectOptions{ContentType: contentType})
	return objectError(ctx, "put", err)
}

// Get returns a stream whose context remains live until Close, cancellation, or timeout.
func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, Metadata, error) {
	if !validKey(key) {
		return nil, Metadata{}, fmt.Errorf("s3 get: %w", ErrInvalidArgument)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	object, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		result := objectError(ctx, "get", err)
		cancel()
		return nil, Metadata{}, result
	}
	info, err := object.Stat()
	if err != nil {
		result := objectError(ctx, "get", err)
		cancel()
		_ = object.Close()
		return nil, Metadata{}, result
	}
	return &objectStream{object: object, ctx: ctx, cancel: cancel}, Metadata{SizeBytes: info.Size, ContentType: info.ContentType}, nil
}

func (s *S3) Stat(ctx context.Context, key string) (Metadata, error) {
	if !validKey(key) {
		return Metadata{}, fmt.Errorf("s3 stat: %w", ErrInvalidArgument)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return Metadata{}, objectError(ctx, "stat", err)
	}
	return Metadata{SizeBytes: info.Size, ContentType: info.ContentType}, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	if !validKey(key) {
		return fmt.Errorf("s3 delete: %w", ErrInvalidArgument)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	err := objectError(ctx, "delete", s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}))
	if errors.Is(err, ErrObjectNotFound) {
		return nil
	}
	return err
}

func validKey(key string) bool {
	return s3utils.CheckValidObjectName(key) == nil && strings.IndexFunc(key, unicode.IsControl) == -1
}

type objectStream struct {
	object   *minio.Object
	ctx      context.Context
	cancel   context.CancelFunc
	once     sync.Once
	closeErr error
}

func (s *objectStream) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := s.object.Read(p)
	if err == io.EOF {
		return n, err
	}
	return n, objectError(s.ctx, "read", err)
}

func (s *objectStream) Close() error {
	s.once.Do(func() {
		s.cancel()
		s.closeErr = objectError(context.Background(), "close", s.object.Close())
	})
	return s.closeErr
}
