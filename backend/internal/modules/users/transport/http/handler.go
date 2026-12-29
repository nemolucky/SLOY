package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountusecase "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type UseCase interface {
	GetProfile(context.Context, uuid.UUID) (*domain.Profile, error)
	UpdateProfile(context.Context, uuid.UUID, int64, usecase.ProfileUpdate) (*domain.Profile, error)
}

type Handler struct {
	usecase UseCase
}

func NewHandler(service UseCase) *Handler {
	return &Handler{usecase: service}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/me", h.Me)
	r.Patch("/me", h.PatchMe)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return
	}
	if r.Body != nil {
		var b [1]byte
		if n, err := io.ReadFull(r.Body, b[:]); n != 0 || err != io.EOF {
			httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
			return
		}
	}
	profile, err := h.usecase.GetProfile(r.Context(), principal.AccountID)
	writeProfile(w, profile, err)
}

func (h *Handler) PatchMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return
	}
	if !httprequest.IsJSON(r) {
		httpresponse.Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Expected application/json")
		return
	}
	var input patchProfileRequest
	if !httprequest.DecodeJSON(w, r, &input) {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
		return
	}
	update := usecase.ProfileUpdate{
		FirstName: input.FirstName.FieldUpdate, LastName: input.LastName.FieldUpdate,
		MiddleName: input.MiddleName.FieldUpdate, Phone: input.Phone.FieldUpdate,
		Telegram: input.Telegram.FieldUpdate,
	}
	if update.Empty() {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
		return
	}
	profile, err := h.usecase.UpdateProfile(r.Context(), principal.AccountID, principal.AuthVersion, update)
	writeProfile(w, profile, err)
}

func writeProfile(w http.ResponseWriter, profile *domain.Profile, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidProfile):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
	case errors.Is(err, domain.ErrProfileNotFound):
		httpresponse.Error(w, http.StatusNotFound, "not_found", "Profile not found")
	case errors.Is(err, accounts.ErrAccountNotFound), errors.Is(err, accounts.ErrAccountDeleted), errors.Is(err, accounts.ErrAccountAnonymized), errors.Is(err, accounts.ErrAccountStateConflict):
		httpresponse.AuthError(w, http.StatusUnauthorized)
	case errors.Is(err, accounts.ErrAccountBlocked):
		httpresponse.AuthError(w, http.StatusForbidden)
	case errors.Is(err, usecase.ErrRepositoryUnavailable), errors.Is(err, accountusecase.ErrRepositoryUnavailable):
		httpresponse.AuthError(w, http.StatusServiceUnavailable)
	case err != nil || profile == nil:
		httpresponse.Error(w, http.StatusInternalServerError, "internal_error", "Internal server error")
	default:
		httpresponse.JSON(w, http.StatusOK, profileResponse{
			ID: profile.ID, FirstName: profile.FirstName, LastName: profile.LastName,
			MiddleName: profile.MiddleName, Phone: profile.Phone, Telegram: profile.Telegram,
			CreatedAt: profile.CreatedAt.UTC(), UpdatedAt: profile.UpdatedAt.UTC(),
		})
	}
}
