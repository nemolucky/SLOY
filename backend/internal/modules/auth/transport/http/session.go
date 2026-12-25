package httpapi

import (
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	refresh, csrf, ok := h.sessionInput(w, r)
	if !ok {
		return
	}
	output, err := h.usecase.Refresh(r.Context(), usecase.RefreshInput{RefreshToken: refresh, CSRFToken: csrf})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	if !h.setTokens(w, output) {
		writeInternalError(w)
		return
	}
	httpresponse.NoContent(w)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	refresh, csrf, ok := h.sessionInput(w, r)
	if !ok {
		return
	}
	if err := h.usecase.Logout(r.Context(), usecase.LogoutInput{RefreshToken: refresh, CSRFToken: csrf}); err != nil {
		writeUseCaseError(w, err)
		return
	}
	h.cookies.ClearTokens(w)
	httpresponse.NoContent(w)
}

func (h *Handler) sessionInput(w http.ResponseWriter, r *http.Request) (domain.Secret, domain.Secret, bool) {
	if r.ContentLength != 0 {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Request body is not allowed")
		return "", "", false
	}
	refresh, err := h.cookies.RefreshToken(r)
	if err != nil || refresh == "" {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return "", "", false
	}
	csrf := r.Header.Values(middleware.CSRFHeader)
	if len(csrf) != 1 || csrf[0] == "" {
		writeUseCaseError(w, domain.ErrInvalidCSRFToken)
		return "", "", false
	}
	return domain.Secret(refresh), domain.Secret(csrf[0]), true
}
