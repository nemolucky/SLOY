package httpapi

import httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"

type Handler struct {
	usecase UseCase
	auth    AuthUseCase
	cookies *httpcookies.Manager
}

func NewHandler(usecase UseCase, auth AuthUseCase, cookies *httpcookies.Manager) *Handler {
	return &Handler{usecase: usecase, auth: auth, cookies: cookies}
}
