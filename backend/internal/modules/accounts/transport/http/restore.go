package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type RestoreOTPRequester interface {
	RequestRestore(context.Context, auth.RequestRestoreInput) (*auth.RegisterOutput, error)
}

func RequestRestore(requester RestoreOTPRequester) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		var input struct {
			Email string `json:"email"`
		}
		if err := decoder.Decode(&input); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) || input.Email == "" {
			httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid email request")
			return
		}
		challenge, err := requester.RequestRestore(r.Context(), auth.RequestRestoreInput{Email: input.Email, IP: peer.Addr().Unmap().WithZone("")})
		switch {
		case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrInvalidClientIP):
			httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid email request")
		case errors.Is(err, auth.ErrVerificationUnavailable), errors.Is(err, auth.ErrOTPDeliveryUnavailable), errors.Is(err, usecase.ErrRepositoryUnavailable):
			httpresponse.Error(w, http.StatusServiceUnavailable, "service_unavailable", "Service temporarily unavailable")
		case err != nil:
			writeAccountOTPError(w, err)
		default:
			httpresponse.JSON(w, http.StatusAccepted, ChallengeResponse{
				ChallengeID: challenge.ChallengeID, ExpiresIn: challenge.ExpiresIn, ResendAfter: challenge.ResendAfter,
			})
		}
	}
}
