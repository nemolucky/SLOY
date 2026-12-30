package http

import (
	"context"
	"errors"
	"net"
	"net/http"

	catalog "github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

var (
	errPayload     = errors.New("catalog payload too large")
	errUploadBusy  = errors.New("catalog upload capacity exhausted")
	errReadTimeout = errors.New("catalog request read timeout")
)

func writeError(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, errPayload), errors.As(err, &tooBig):
		httpresponse.Error(w, 413, "payload_too_large", "Request body too large")
	case errors.Is(err, errReadTimeout):
		httpresponse.Error(w, 408, "request_timeout", "Request body read timed out")
	case errors.Is(err, errUploadBusy):
		httpresponse.Error(w, 429, "rate_limited", "Too many requests")
	case errors.Is(err, httprequest.ErrUnsupportedMediaType):
		httpresponse.Error(w, 415, "unsupported_media_type", "Unsupported media type")
	case errors.Is(err, catalog.ErrCategoryNotFound), errors.Is(err, catalog.ErrProductNotFound), errors.Is(err, images.ErrImageNotFound):
		httpresponse.Error(w, 404, "not_found", "Resource not found")
	case errors.Is(err, usecase.ErrCategoryCycle):
		httpresponse.Error(w, 409, "category_cycle", "Category move would create a cycle")
	case errors.Is(err, usecase.ErrCategoryDepthExceeded):
		httpresponse.Error(w, 409, "category_depth_exceeded", "Category depth exceeded")
	case errors.Is(err, usecase.ErrPublicationRequirements):
		httpresponse.Error(w, 409, "publication_requirements_not_met", "Publication requirements not met")
	case errors.Is(err, images.ErrImageNotReady):
		httpresponse.Error(w, 409, "image_not_ready", "Image is not ready")
	case errors.Is(err, images.ErrImageReferenced):
		httpresponse.Error(w, 409, "image_referenced", "Image is referenced")
	case errors.Is(err, catalog.ErrImageLimitExceeded):
		httpresponse.Error(w, 400, "image_limit_exceeded", "Too many images")
	case errors.Is(err, errRequest), errors.Is(err, usecase.ErrInvalidUpdate), errors.Is(err, usecase.ErrInvalidMembership),
		errors.Is(err, catalog.ErrInvalidTitle), errors.Is(err, catalog.ErrInvalidParent), errors.Is(err, catalog.ErrInvalidDescription),
		errors.Is(err, catalog.ErrInvalidPrice), errors.Is(err, catalog.ErrInvalidUnit), errors.Is(err, catalog.ErrInvalidWeight),
		errors.Is(err, catalog.ErrInvalidNutrition), errors.Is(err, catalog.ErrInvalidCategoryIDs),
		errors.Is(err, catalog.ErrInvalidImageIDs), errors.Is(err, catalog.ErrInvalidList),
		errors.Is(err, processing.ErrUnsupportedFormat), errors.Is(err, processing.ErrInvalidImage), errors.Is(err, processing.ErrLimitExceeded):
		httpresponse.Error(w, 400, "invalid_request", "Invalid request")
	case errors.Is(err, storage.ErrStorageUnavailable), errors.Is(err, storage.ErrAccessDenied),
		errors.Is(err, context.DeadlineExceeded), postgres.ConnectionUnavailable(err):
		httpresponse.Error(w, 503, "service_unavailable", "Service unavailable")
	default:
		httpresponse.Error(w, 500, "internal_error", "Internal server error")
	}
}

func multipartError(err error) error {
	var limit *http.MaxBytesError
	var network net.Error
	switch {
	case errors.As(err, &limit):
		return err
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return errReadTimeout
	case errors.Is(err, context.Canceled):
		return err
	default:
		return errRequest
	}
}
