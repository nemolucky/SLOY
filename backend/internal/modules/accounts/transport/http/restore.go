package httpapi

import (
	"errors"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) Restore(w http.ResponseWriter, r *http.Request) {
	var input httpdto.EmailRequest
	ip, err := httprequest.ClientIP(r)
	if err != nil || !httprequest.DecodeJSON(w, r, &input) || input.Email == "" {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid email request")
		return
	}
	challenge, err := h.auth.RequestRestore(r.Context(), auth.RequestRestoreInput{Email: input.Email, IP: ip})
	switch {
	case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrInvalidClientIP):
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid email request")
	case errors.Is(err, auth.ErrVerificationUnavailable), errors.Is(err, auth.ErrOTPDeliveryUnavailable), errors.Is(err, usecase.ErrRepositoryUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, "service_unavailable", "Service temporarily unavailable")
	case err != nil:
		writeAccountOTPError(w, err)
	default:
		httpresponse.JSON(w, http.StatusAccepted, httpdto.ChallengeResponse{
			ChallengeID: challenge.ChallengeID, ExpiresIn: challenge.ExpiresIn, ResendAfter: challenge.ResendAfter,
		})
	}
}
