package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

type UseCase interface {
	OpenPublic(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error)
}

type Handler struct {
	images UseCase
	log    *slog.Logger
}

func NewHandler(images UseCase, log *slog.Logger) *Handler {
	return &Handler{images: images, log: log}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/{id}", h.get)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	rawID := chi.URLParam(r, "id")
	id, err := uuid.Parse(rawID)
	if err != nil || len(rawID) != 36 || id == uuid.Nil {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid image ID")
		return
	}
	ctx := r.Context()
	image, stream, err := h.images.OpenPublic(ctx, id)
	if stream != nil {
		defer func() { _ = stream.Close() }()
	}
	if err != nil {
		writeImageError(w, err)
		return
	}
	if image == nil || stream == nil || image.ContentType == nil || image.SizeBytes == nil ||
		domain.ValidateReadyMetadata(*image.ContentType, *image.SizeBytes) != nil {
		writeImageError(w, domain.ErrInvalidImage)
		return
	}
	if ctx.Err() != nil {
		panic(http.ErrAbortHandler)
	}

	size := *image.SizeBytes
	headers := w.Header()
	headers.Set("Content-Type", *image.ContentType)
	headers.Set("Content-Length", strconv.FormatInt(size, 10))
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	written, err := io.Copy(w, io.LimitReader(stream, size))
	if err != nil || written != size {
		reason := "stream_error"
		if ctx.Err() != nil {
			reason = "request_canceled"
		} else if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			reason = "short_body"
		} else if errors.Is(err, context.DeadlineExceeded) {
			reason = "stream_timeout"
		}
		h.log.WarnContext(ctx, "image response interrupted", "reason", reason, "bytes_written", written, "expected_bytes", size)
		panic(http.ErrAbortHandler)
	}
}

func writeImageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrImageNotFound):
		httpresponse.Error(w, http.StatusNotFound, "not_found", "Image not found")
	case errors.Is(err, storage.ErrStorageUnavailable), errors.Is(err, context.DeadlineExceeded), postgres.ConnectionUnavailable(err):
		httpresponse.Error(w, http.StatusServiceUnavailable, "service_unavailable", "Service temporarily unavailable")
	default:
		httpresponse.Error(w, http.StatusInternalServerError, "internal_error", "Internal server error")
	}
}
