package httpapi

import (
	"errors"
	"net/http"

	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountsusecase "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func writeUseCaseError(w http.ResponseWriter, err error) {
	var limited *usecase.RateLimitError
	switch {
	case errors.As(err, &limited):
		httpresponse.RateLimited(w, limited.RetryAfter, limited.Code())
	case errors.Is(err, usecase.ErrInvalidEmail), errors.Is(err, usecase.ErrInvalidClientIP), errors.Is(err, usecase.ErrInvalidVerificationInput):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
	case errors.Is(err, domain.ErrInvalidOTP):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_otp", "Invalid or expired verification code")
	case errors.Is(err, domain.ErrInvalidCSRFToken):
		httpresponse.Error(w, http.StatusForbidden, "csrf_invalid", "Invalid CSRF token")
	case errors.Is(err, accounts.ErrAccountStateConflict), errors.Is(err, accounts.ErrAccountAlreadyExists), errors.Is(err, accounts.ErrRestorePeriodExpired):
		httpresponse.Error(w, http.StatusConflict, "account_state_conflict", "Account state conflict")
	case errors.Is(err, usecase.ErrVerificationUnavailable), errors.Is(err, usecase.ErrOTPDeliveryUnavailable),
		errors.Is(err, usecase.ErrDependencyUnavailable), errors.Is(err, accountsusecase.ErrRepositoryUnavailable):
		httpresponse.AuthError(w, http.StatusServiceUnavailable)
	default:
		if status := httpresponse.AuthenticationStatus(err); status != http.StatusServiceUnavailable {
			httpresponse.AuthError(w, status)
			return
		}
		writeInternalError(w)
	}
}

func writeInternalError(w http.ResponseWriter) {
	httpresponse.Error(w, http.StatusInternalServerError, "internal_error", "Internal server error")
}
