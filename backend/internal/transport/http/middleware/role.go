package middleware

import (
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"net/http"
	"slices"
)

func RequireRole(roles ...accounts.Role) func(http.Handler) http.Handler {
	allowed := slices.Clone(roles)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok {
				httpresponse.AuthError(w, http.StatusUnauthorized)
				return
			}
			if !slices.Contains(allowed, principal.Role) {
				httpresponse.AuthError(w, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
