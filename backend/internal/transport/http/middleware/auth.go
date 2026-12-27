package middleware

import (
	"context"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"net/http"
)

type Authenticator interface {
	Authenticate(context.Context, domain.Secret) (*domain.Principal, error)
}

func Authenticate(authenticator Authenticator, cookies *httpcookies.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, err := cookies.AccessToken(r)
			if err != nil || token == "" {
				httpresponse.AuthError(w, http.StatusUnauthorized)
				return
			}
			principal, err := authenticator.Authenticate(r.Context(), domain.Secret(token))
			if err != nil {
				httpresponse.AuthError(w, httpresponse.AuthenticationStatus(err))
				return
			}
			if principal == nil {
				httpresponse.AuthError(w, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), *principal)))
		})
	}
}
