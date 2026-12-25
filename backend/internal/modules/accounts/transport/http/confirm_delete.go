package httpapi

import (
	"net/http"

	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) ConfirmDelete(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	var input httpdto.OTPVerificationRequest
	ip, err := httprequest.ClientIP(r)
	if err != nil || !httprequest.DecodeJSON(w, r, &input) || !input.Valid() {
		writeAccountOTPError(w, auth.ErrInvalidVerificationInput)
		return
	}
	err = h.auth.ConfirmDelete(r.Context(), auth.ConfirmDeleteInput{
		IP: ip, AccountID: principal.AccountID, SessionID: principal.SessionID, ChallengeID: input.ChallengeID, Code: input.Code,
	})
	if err != nil {
		writeAccountOTPError(w, err)
		return
	}
	h.cookies.ClearTokens(w)
	httpresponse.NoContent(w)
}
