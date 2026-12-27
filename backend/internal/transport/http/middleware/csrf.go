package middleware

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"net/http"
)

type CSRFValidator interface {
	ValidateCSRF(context.Context, uuid.UUID, uuid.UUID, domain.Secret) error
}

const CSRFHeader = "X-CSRF-Token"

func RequireCSRF(validator CSRFValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if safeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			principal, ok := PrincipalFromContext(r.Context())
			if !ok {
				httpresponse.AuthError(w, http.StatusUnauthorized)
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
				httpresponse.AuthError(w, httpresponse.AuthenticationStatus(err))
			}
		})
	}
}
