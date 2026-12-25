package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type DeleteConfirmer interface {
	ConfirmDelete(context.Context, auth.ConfirmDeleteInput) error
}

func ConfirmDelete(confirmer DeleteConfirmer, cookies *httpcookies.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, ok := utils.PrincipalFromContext(r.Context())
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			writeAccountOTPError(w, auth.ErrInvalidVerificationInput)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		var input OTPVerificationRequest
		if err := decoder.Decode(&input); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
			writeAccountOTPError(w, auth.ErrInvalidVerificationInput)
			return
		}
		err = confirmer.ConfirmDelete(r.Context(), auth.ConfirmDeleteInput{
			AccountID: principal.AccountID, SessionID: principal.SessionID, ChallengeID: input.ChallengeID, Code: input.Code,
		})
		if err != nil {
			writeAccountOTPError(w, err)
			return
		}
		cookies.ClearTokens(w)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}
