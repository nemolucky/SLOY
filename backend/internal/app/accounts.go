package app

import (
	"github.com/go-chi/chi/v5"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
)

func accountsRoutes(reader accountshttp.UseCase, auth *authHTTP) moduleRoutes {
	handler := accountshttp.NewHandler(reader, auth.usecase, auth.cookies)
	return moduleRoutes{
		path: "/api/v1/accounts",
		register: func(r chi.Router) {
			r.With(auth.authenticate, authhttp.RequireRole(accounts.RoleCustomer, accounts.RoleAdmin)).
				Get("/me", handler.Me)
			r.With(auth.requireOrigin, authhttp.RequireJSON).Post("/restore", handler.Restore)
			protected := r.With(auth.requireOrigin, auth.authenticate, auth.requireCSRF)
			protected.Post("/me/delete", handler.RequestDelete)
			protected.Delete("/me", handler.ConfirmDelete)
		},
	}
}
