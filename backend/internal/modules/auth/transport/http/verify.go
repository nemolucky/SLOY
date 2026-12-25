package httpapi

import (
	"errors"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	var input httpdto.OTPVerificationRequest
	ip, err := httprequest.ClientIP(r)
	if err != nil || !httprequest.DecodeJSON(w, r, &input) || !input.Valid() {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid verification request")
		return
	}
	output, err := h.usecase.Verify(r.Context(), usecase.VerifyInput{IP: ip, ChallengeID: input.ChallengeID, Code: input.Code})
	if err != nil {
		if errors.Is(err, usecase.ErrAccountUnavailable) {
			err = accounts.ErrAccountStateConflict
		}
		writeUseCaseError(w, err)
		return
	}
	if output == nil || output.Account == nil || output.Account.Email == nil || output.CSRFToken == "" || !h.setTokens(w, &output.TokenPair) {
		writeInternalError(w)
		return
	}
	httpresponse.JSON(w, http.StatusOK, httpdto.VerifyResponse{
		Account: httpdto.Account(output.Account), CSRFToken: string(output.CSRFToken),
	})
}
