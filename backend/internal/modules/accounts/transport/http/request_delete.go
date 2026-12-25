package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type DeleteOTPRequester interface {
	RequestDelete(context.Context, auth.RequestDeleteInput) (*auth.RegisterOutput, error)
}

func RequestDelete(requester DeleteOTPRequester) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, ok := utils.PrincipalFromContext(r.Context())
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || r.ContentLength != 0 {
			httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
			return
		}
		challenge, err := requester.RequestDelete(r.Context(), auth.RequestDeleteInput{
			AccountID: principal.AccountID, SessionID: principal.SessionID, IP: peer.Addr().Unmap().WithZone(""),
		})
		if err != nil {
			writeAccountOTPError(w, err)
			return
		}
		httpresponse.JSON(w, http.StatusAccepted, ChallengeResponse{
			ChallengeID: challenge.ChallengeID, ExpiresIn: challenge.ExpiresIn, ResendAfter: challenge.ResendAfter,
		})
	}
}

func writeAccountOTPError(w http.ResponseWriter, err error) {
	var limited *auth.RateLimitError
	switch {
	case errors.As(err, &limited):
		seconds := limited.RetryAfter / time.Second
		if limited.RetryAfter%time.Second > 0 {
			seconds++
		}
		w.Header().Set("Retry-After", strconv.FormatInt(int64(max(1, seconds)), 10))
		httpresponse.Error(w, http.StatusTooManyRequests, "rate_limited", "Too many requests")
	case errors.Is(err, domain.ErrAccountNotFound), errors.Is(err, domain.ErrAccountDeleted),
		errors.Is(err, domain.ErrAccountAnonymized), errors.Is(err, auth.ErrAccountUnavailable),
		errors.Is(err, authdomain.ErrSessionNotFound), errors.Is(err, authdomain.ErrSessionExpired),
		errors.Is(err, authdomain.ErrSessionAccountMismatch):
		httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
	case errors.Is(err, domain.ErrAccountBlocked):
		httpresponse.Error(w, http.StatusForbidden, "account_forbidden", "Access forbidden")
	case errors.Is(err, domain.ErrAccountStateConflict), errors.Is(err, auth.ErrInvalidEmail):
		httpresponse.Error(w, http.StatusConflict, "account_state_conflict", "Account state conflict")
	case errors.Is(err, authdomain.ErrInvalidOTP):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_otp", "Invalid or expired verification code")
	case errors.Is(err, auth.ErrInvalidClientIP), errors.Is(err, auth.ErrInvalidVerificationInput):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
	case errors.Is(err, auth.ErrOTPDeliveryUnavailable), errors.Is(err, auth.ErrDeleteVerificationUnavailable), errors.Is(err, usecase.ErrRepositoryUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, "service_unavailable", "Service temporarily unavailable")
	default:
		httpresponse.Error(w, http.StatusInternalServerError, "internal_error", "Internal server error")
	}
}
