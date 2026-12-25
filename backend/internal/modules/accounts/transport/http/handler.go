package httpapi

import "github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"

type Handler struct {
	usecase UseCase
	auth    AuthUseCase
	cookies *httpcookies.Manager
}

func NewHandler(usecase UseCase, auth AuthUseCase, cookies *httpcookies.Manager) *Handler {
	return &Handler{usecase: usecase, auth: auth, cookies: cookies}
}
