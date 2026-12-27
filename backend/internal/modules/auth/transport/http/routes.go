package httpapi

import (
	"github.com/go-chi/chi/v5"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	json := r.With(middleware.RequireJSON)
	json.Post("/register", h.Register)
	json.Post("/login", h.Login)
	json.Post("/verify", h.Verify)
	r.Post("/refresh", h.Refresh)
	r.Post("/logout", h.Logout)
	r.Get("/csrf", h.GetCSRFToken)
}
