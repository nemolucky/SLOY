package app

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/nemolucky/SLOY/backend/internal/config"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	baskethttp "github.com/nemolucky/SLOY/backend/internal/modules/basket/transport/http"
	cataloghttp "github.com/nemolucky/SLOY/backend/internal/modules/catalog/transport/http"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	usershttp "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
)

func newRouter(readiness func(context.Context) error, auth *authHTTP, accountHandler *accountshttp.Handler, usersHandler *usershttp.Handler, imagesHandler *imageshttp.Handler, catalogHandler *cataloghttp.Handler, basketHandler *baskethttp.Handler, trusted []netip.Prefix) *chi.Mux {
	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID, chimiddleware.Recoverer)
	router.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.Get("/health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if readiness(ctx) != nil {
			http.Error(w, "dependency unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	router.Route("/api/v1", func(api chi.Router) {
		api.Use(httprequest.TrustedClientIP(trusted))
		api.Route("/images", imagesHandler.RegisterRoutes)
		api.Route("/catalog", catalogHandler.RegisterPublicRoutes)
		basketHandler.RegisterReadRoutes(api.With(auth.authenticate))
		basketHandler.RegisterMutationRoutes(api.With(auth.requireOrigin, auth.authenticate, auth.requireCSRF))
		api.Route("/admin/catalog", func(r chi.Router) {
			r.Group(func(read chi.Router) {
				read.Use(auth.authenticate, middleware.RequireRole(accounts.RoleAdmin))
				catalogHandler.RegisterAdminReadRoutes(read)
			})
			r.Group(func(write chi.Router) {
				write.Use(auth.requireOrigin, auth.authenticate, middleware.RequireRole(accounts.RoleAdmin), auth.requireCSRF)
				catalogHandler.RegisterAdminWriteRoutes(write)
			})
		})
		api.Route("/auth", func(r chi.Router) {
			r.Group(func(browser chi.Router) {
				browser.Use(auth.requireOrigin)
				auth.handler.RegisterRoutes(browser)
			})
		})
		api.Route("/users", func(r chi.Router) {
			r.Use(auth.requireOrigin, auth.authenticate, middleware.RequireRole(accounts.RoleCustomer, accounts.RoleAdmin), auth.requireCSRF)
			usersHandler.RegisterRoutes(r)
		})
		api.Route("/accounts", func(r chi.Router) {
			r.Group(func(browser chi.Router) {
				browser.Use(auth.requireOrigin)
				accountHandler.RegisterPublicRoutes(browser)
				browser.Group(func(protected chi.Router) {
					protected.Use(auth.authenticate, middleware.RequireRole(accounts.RoleCustomer, accounts.RoleAdmin), auth.requireCSRF)
					accountHandler.RegisterProtectedRoutes(protected)
				})
			})
		})
	})
	return router
}

func newHTTPServer(cfg config.HTTPServerConfig, router http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
	}
}
