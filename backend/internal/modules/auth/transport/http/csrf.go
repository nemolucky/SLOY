package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
)

const (
	CSRFHeader        = "X-CSRF-Token"
	RefreshCookieName = "refresh_token"
)

type CSRFValidator interface {
	ValidateCSRF(context.Context, uuid.UUID, uuid.UUID, domain.Secret) error
}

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
				writeAPIError(w, http.StatusForbidden, "csrf_invalid", "Invalid CSRF token")
				return
			}
			err := validator.ValidateCSRF(r.Context(), principal.AccountID, principal.SessionID, domain.Secret(values[0]))
			switch {
			case err == nil:
				next.ServeHTTP(w, r)
			case errors.Is(err, domain.ErrInvalidCSRFToken):
				writeAPIError(w, http.StatusForbidden, "csrf_invalid", "Invalid CSRF token")
			default:
				writeAuthError(w, authenticationStatus(err))
			}
		})
	}
}

type CSRFTokenGetter interface {
	GetCSRFToken(context.Context, domain.Secret, domain.Secret) (domain.Secret, error)
}

func GetCSRFToken(getter CSRFTokenGetter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		csrfToken, err := getter.GetCSRFToken(r.Context(), cookieSecret(r, AccessCookieName), cookieSecret(r, RefreshCookieName))
		if err != nil {
			writeAuthError(w, authenticationStatus(err))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			CSRFToken string `json:"csrf_token"`
		}{CSRFToken: string(csrfToken)})
	}
}

func cookieSecret(r *http.Request, name string) domain.Secret {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return domain.Secret(cookie.Value)
}
