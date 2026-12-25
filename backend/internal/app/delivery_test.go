package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/nemolucky/SLOY/backend/internal/config"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
)

func TestDeliveryProbes(t *testing.T) {
	for _, available := range []bool{false, true} {
		calls := 0
		server := newDelivery(config.HTTPServerConfig{}, func(ctx context.Context) error {
			calls++
			if _, ok := ctx.Deadline(); !ok {
				t.Error("readiness check needs a deadline")
			}
			if !available {
				return errors.New("private connection details")
			}
			return nil
		})
		live := httptest.NewRecorder()
		server.Handler.ServeHTTP(live, httptest.NewRequest(http.MethodGet, "/health/live", nil))
		if live.Code != http.StatusOK || calls != 0 {
			t.Fatal("liveness must not check dependencies")
		}
		ready := httptest.NewRecorder()
		server.Handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
		want := http.StatusServiceUnavailable
		if available {
			want = http.StatusOK
		}
		if ready.Code != want || calls != 1 {
			t.Fatalf("readiness: got %d, want %d, calls=%d", ready.Code, want, calls)
		}
		if !available && ready.Body.String() != "dependency unavailable\n" {
			t.Fatal("readiness exposed internal error")
		}
	}
}

func TestDeliveryRegistersModule(t *testing.T) {
	server := newDelivery(config.HTTPServerConfig{}, func(context.Context) error { return nil }, moduleRoutes{
		path: "/api/v1/example",
		register: func(r chi.Router) {
			r.Get("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		},
	})
	response := httptest.NewRecorder()
	server.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/example/", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("module route: %d", response.Code)
	}
}

func TestAccountsMeRouteRequiresAuthentication(t *testing.T) {
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	server := newDelivery(config.HTTPServerConfig{}, nil, accountsRoutes(nil, &authHTTP{
		cookies: cookies, authenticate: authhttp.Authenticate(nil, cookies), requireCSRF: authhttp.RequireCSRF(nil), requireOrigin: authhttp.RequireOrigin(nil),
	}))
	res := httptest.NewRecorder()
	server.Handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/accounts/me", nil))
	if res.Code != http.StatusUnauthorized || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unauthenticated Accounts Me: HTTP %d", res.Code)
	}
}
