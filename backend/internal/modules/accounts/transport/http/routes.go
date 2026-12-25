package httpapi

import (
	"github.com/go-chi/chi/v5"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

func (h *Handler) RegisterPublicRoutes(r chi.Router) {
	r.With(middleware.RequireJSON).Post("/restore", h.Restore)
}

func (h *Handler) RegisterProtectedRoutes(r chi.Router) {
	r.Get("/me", h.Me)
	r.Post("/me/delete", h.RequestDelete)
	r.With(middleware.RequireJSON).Delete("/me", h.ConfirmDelete)
}
