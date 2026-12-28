package storage

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/minio/minio-go/v7"
)

var (
	ErrObjectNotFound     = errors.New("object not found")
	ErrInvalidArgument    = errors.New("invalid storage argument")
	ErrStorageUnavailable = errors.New("storage unavailable")
	ErrAccessDenied       = errors.New("storage access denied")
	errRequestFailed      = errors.New("storage request failed")
)

// Error messages omit SDK response text and URLs. The cause remains inspectable.
type requestError struct {
	operation string
	kind      error
	cause     error
}

func (e *requestError) Error() string        { return "s3 " + e.operation + ": " + e.kind.Error() }
func (e *requestError) Is(target error) bool { return target == e.kind }
func (e *requestError) Unwrap() error        { return e.cause }

func objectError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	kind := ctx.Err()
	if kind == nil {
		kind = classify(err)
	}
	return &requestError{operation: operation, kind: kind, cause: err}
}

func classify(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	var response minio.ErrorResponse
	if errors.As(err, &response) {
		switch response.Code {
		case "NoSuchKey", "NoSuchObject":
			return ErrObjectNotFound
		case "NoSuchBucket", "SlowDown", "ServiceUnavailable", "InternalError":
			return ErrStorageUnavailable
		case "InvalidArgument", "InvalidBucketName", "XMinioInvalidObjectName", "InvalidRequest", "IncompleteBody":
			return ErrInvalidArgument
		case "AccessDenied", "Forbidden", "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidToken":
			return ErrAccessDenied
		}
		if response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusUnauthorized {
			return ErrAccessDenied
		}
		if response.StatusCode >= 500 {
			return ErrStorageUnavailable
		}
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrStorageUnavailable
	}
	return errRequestFailed
}
