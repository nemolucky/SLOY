package httpapi

import (
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) GetCSRFToken(w http.ResponseWriter, r *http.Request) {
	access, accessErr := h.cookies.AccessToken(r)
	refresh, refreshErr := h.cookies.RefreshToken(r)
	if accessErr != nil || refreshErr != nil {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return
	}
	csrfToken, err := h.usecase.GetCSRFToken(r.Context(), domain.Secret(access), domain.Secret(refresh))
	if err != nil {
		httpresponse.AuthError(w, httpresponse.AuthenticationStatus(err))
		return
	}
	httpresponse.JSON(w, http.StatusOK, httpdto.CSRFResponse{CSRFToken: string(csrfToken)})
}
