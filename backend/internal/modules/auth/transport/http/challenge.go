package httpapi

import (
	"context"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	h.requestChallenge(w, r, h.usecase.Register)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	h.requestChallenge(w, r, h.usecase.Login)
}

func (h *Handler) requestChallenge(w http.ResponseWriter, r *http.Request, request func(context.Context, usecase.RegisterInput) (*usecase.RegisterOutput, error)) {
	var input httpdto.EmailRequest
	ip, err := httprequest.ClientIP(r)
	if err != nil || !httprequest.DecodeJSON(w, r, &input) || input.Email == "" {
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid email request")
		return
	}
	challenge, err := request(r.Context(), usecase.RegisterInput{Email: input.Email, IP: ip})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	if challenge == nil {
		writeInternalError(w)
		return
	}
	httpresponse.JSON(w, http.StatusOK, httpdto.ChallengeResponse{
		ChallengeID: challenge.ChallengeID, ExpiresIn: challenge.ExpiresIn, ResendAfter: challenge.ResendAfter,
	})
}
