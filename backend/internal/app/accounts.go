package app

import (
	"github.com/go-chi/chi/v5"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
)

func accountsRoutes(reader accountshttp.MeReader, auth *authHTTP) moduleRoutes {
	return moduleRoutes{
		path: "/api/v1/accounts",
		register: func(r chi.Router) {
			r.With(auth.authenticate, authhttp.RequireRole(accounts.RoleCustomer, accounts.RoleAdmin)).
				Get("/me", accountshttp.Me(reader))
			r.With(auth.requireOrigin, authhttp.RequireJSON).Post("/restore", accountshttp.RequestRestore(auth.usecase))
			protected := r.With(auth.requireOrigin, auth.authenticate, auth.requireCSRF)
			protected.Post("/me/delete", accountshttp.RequestDelete(auth.usecase))
			protected.Delete("/me", accountshttp.ConfirmDelete(auth.usecase, auth.cookies))
		},
	}
}
