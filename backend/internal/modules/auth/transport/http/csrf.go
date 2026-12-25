package httpapi

import (
	"errors"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

const CSRFHeader = "X-CSRF-Token"

func RequireCSRF(validator CSRFValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if safeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			principal, ok := utils.PrincipalFromContext(r.Context())
			if !ok {
				writeAuthError(w, http.StatusUnauthorized)
				return
			}
			values := r.Header.Values(CSRFHeader)
			if len(values) != 1 || values[0] == "" {
				httpresponse.Error(w, http.StatusForbidden, "csrf_invalid", "Invalid CSRF token")
				return
			}
			err := validator.ValidateCSRF(r.Context(), principal.AccountID, principal.SessionID, domain.Secret(values[0]))
			switch {
			case err == nil:
				next.ServeHTTP(w, r)
			case errors.Is(err, domain.ErrInvalidCSRFToken):
				httpresponse.Error(w, http.StatusForbidden, "csrf_invalid", "Invalid CSRF token")
			default:
				writeAuthError(w, authenticationStatus(err))
			}
		})
	}
}

func (h *Handler) GetCSRFToken(w http.ResponseWriter, r *http.Request) {
	access, accessErr := h.cookies.AccessToken(r)
	refresh, refreshErr := h.cookies.RefreshToken(r)
	if accessErr != nil || refreshErr != nil {
		writeAuthError(w, http.StatusUnauthorized)
		return
	}
	csrfToken, err := h.usecase.GetCSRFToken(r.Context(), domain.Secret(access), domain.Secret(refresh))
	if err != nil {
		writeAuthError(w, authenticationStatus(err))
		return
	}
	httpresponse.JSON(w, http.StatusOK, httpdto.CSRFResponse{CSRFToken: string(csrfToken)})
}
