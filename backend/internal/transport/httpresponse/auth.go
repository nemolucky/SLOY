package httpresponse

import (
	"errors"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"net/http"
)

func AuthenticationStatus(err error) int {
	switch {
	case errors.Is(err, accounts.ErrAccountBlocked):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrInvalidToken), errors.Is(err, domain.ErrTokenExpired),
		errors.Is(err, domain.ErrInvalidTokenType), errors.Is(err, domain.ErrRefreshTokenMismatch),
		errors.Is(err, domain.ErrRefreshTokenReused), errors.Is(err, domain.ErrSessionNotFound),
		errors.Is(err, domain.ErrSessionExpired), errors.Is(err, domain.ErrSessionAccountMismatch),
		errors.Is(err, usecase.ErrAccountUnavailable), errors.Is(err, accounts.ErrAccountNotFound),
		errors.Is(err, accounts.ErrAccountDeleted), errors.Is(err, accounts.ErrAccountAnonymized):
		return http.StatusUnauthorized
	default:
		return http.StatusServiceUnavailable
	}
}

func AuthError(w http.ResponseWriter, status int) {
	var code, message string
	switch status {
	case http.StatusUnauthorized:
		code, message = "unauthorized", "Authentication required"
	case http.StatusForbidden:
		code, message = "account_forbidden", "Access forbidden"
	default:
		code, message = "service_unavailable", "Service temporarily unavailable"
	}
	Error(w, status, code, message)
}
