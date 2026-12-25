package app

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
)

func accountsRoutes(reader accountshttp.MeReader, authenticate func(http.Handler) http.Handler) moduleRoutes {
	return moduleRoutes{
		path: "/api/v1/accounts",
		register: func(r chi.Router) {
			r.With(authenticate, authhttp.RequireRole(accounts.RoleCustomer, accounts.RoleAdmin)).
				Get("/me", accountshttp.Me(reader))
		},
	}
}
