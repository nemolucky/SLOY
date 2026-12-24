package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
)

const AccessCookieName = "access_token"

type Authenticator interface {
	Authenticate(context.Context, domain.Secret) (*domain.Principal, error)
}

func Authenticate(authenticator Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(AccessCookieName)
			if err != nil || cookie.Value == "" {
				writeAuthError(w, http.StatusUnauthorized)
				return
			}
			principal, err := authenticator.Authenticate(r.Context(), domain.Secret(cookie.Value))
			if err != nil {
				writeAuthError(w, authenticationStatus(err))
				return
			}
			if principal == nil {
				writeAuthError(w, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(utils.WithPrincipal(r.Context(), *principal)))
		})
	}
}

func RequireRole(roles ...accounts.Role) func(http.Handler) http.Handler {
	allowed := slices.Clone(roles)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := utils.PrincipalFromContext(r.Context())
			if !ok {
				writeAuthError(w, http.StatusUnauthorized)
				return
			}
			if !slices.Contains(allowed, principal.Role) {
				writeAuthError(w, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func authenticationStatus(err error) int {
	switch {
	case errors.Is(err, accounts.ErrAccountBlocked):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrInvalidToken), errors.Is(err, domain.ErrTokenExpired),
		errors.Is(err, domain.ErrInvalidTokenType), errors.Is(err, domain.ErrSessionNotFound),
		errors.Is(err, domain.ErrSessionExpired), errors.Is(err, domain.ErrSessionAccountMismatch),
		errors.Is(err, usecase.ErrAccountUnavailable), errors.Is(err, accounts.ErrAccountNotFound),
		errors.Is(err, accounts.ErrAccountDeleted), errors.Is(err, accounts.ErrAccountAnonymized):
		return http.StatusUnauthorized
	default:
		return http.StatusServiceUnavailable
	}
}

func writeAuthError(w http.ResponseWriter, status int) {
	var code, message string
	switch status {
	case http.StatusUnauthorized:
		code, message = "unauthorized", "Authentication required"
	case http.StatusForbidden:
		code, message = "account_forbidden", "Access forbidden"
	default:
		code, message = "service_unavailable", "Service temporarily unavailable"
	}
	writeAPIError(w, status, code, message)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response := struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{Code: code, Message: message}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
