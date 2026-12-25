package httpapi

import (
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
)

type Handler struct {
	usecase UseCase
	cookies *httpcookies.Manager
}

func NewHandler(usecase UseCase, cookies *httpcookies.Manager) *Handler {
	return &Handler{usecase: usecase, cookies: cookies}
}

func (h *Handler) setTokens(w http.ResponseWriter, pair *domain.TokenPair) bool {
	if pair == nil {
		return false
	}
	return h.cookies.SetTokens(w, httpcookies.Tokens{
		AccessToken: string(pair.AccessToken), AccessExpiresAt: pair.AccessExpiresAt,
		RefreshToken: string(pair.RefreshToken), RefreshExpiresAt: pair.RefreshExpiresAt,
	}) == nil
}
