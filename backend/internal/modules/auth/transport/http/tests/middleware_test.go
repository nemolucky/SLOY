package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
)

type authenticatorFunc func(context.Context, domain.Secret) (*domain.Principal, error)

func (f authenticatorFunc) Authenticate(ctx context.Context, token domain.Secret) (*domain.Principal, error) {
	return f(ctx, token)
}

func TestPrincipalContext(t *testing.T) {
	p := domain.Principal{AccountID: uuid.New(), SessionID: uuid.New(), Role: accounts.RoleCustomer}
	if _, ok := utils.PrincipalFromContext(t.Context()); ok {
		t.Fatal("unexpected principal")
	}
	if got, ok := utils.PrincipalFromContext(utils.WithPrincipal(t.Context(), p)); !ok || got != p {
		t.Fatal("principal lost")
	}
}

func TestAuthenticateMiddleware(t *testing.T) {
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	principal := domain.Principal{AccountID: uuid.New(), SessionID: uuid.New(), Role: accounts.RoleCustomer}
	for _, tc := range []struct {
		name      string
		hasCookie bool
		err       error
		status    int
		code      string
	}{
		{"no cookie", false, nil, 401, "unauthorized"},
		{"valid", true, nil, 204, ""},
		{"invalid", true, domain.ErrInvalidToken, 401, "unauthorized"},
		{"expired JWT", true, domain.ErrTokenExpired, 401, "unauthorized"},
		{"wrong type", true, domain.ErrInvalidTokenType, 401, "unauthorized"},
		{"missing session", true, domain.ErrSessionNotFound, 401, "unauthorized"},
		{"expired session", true, domain.ErrSessionExpired, 401, "unauthorized"},
		{"account mismatch", true, domain.ErrSessionAccountMismatch, 401, "unauthorized"},
		{"unavailable account", true, usecase.ErrAccountUnavailable, 401, "unauthorized"},
		{"blocked", true, accounts.ErrAccountBlocked, 403, "account_forbidden"},
		{"dependency unavailable", true, errors.New("private storage detail"), 503, "service_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, nextCalls := 0, 0
			authenticate := httpapi.Authenticate(authenticatorFunc(func(_ context.Context, token domain.Secret) (*domain.Principal, error) {
				calls++
				if token != "fixture" {
					t.Fatal("wrong cookie passed")
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &principal, nil
			}), cookies)
			req := httptest.NewRequest(http.MethodGet, "/protected?access_token=ignored", nil)
			req.Header.Set("Authorization", "Bearer ignored")
			if tc.hasCookie {
				req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: "fixture"})
			}
			w := httptest.NewRecorder()
			authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalls++
				if got, ok := utils.PrincipalFromContext(r.Context()); !ok || got != principal {
					t.Fatal("principal lost")
				}
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(w, req)
			if (calls == 1) != tc.hasCookie || (nextCalls == 1) != (tc.status == 204) {
				t.Fatalf("calls=%d, next=%d", calls, nextCalls)
			}
			assertAuthResponse(t, w, tc.status, tc.code)
		})
	}
}

func TestRequireRole(t *testing.T) {
	for _, tc := range []struct {
		name    string
		role    accounts.Role
		allowed []accounts.Role
		status  int
		code    string
	}{
		{"customer", accounts.RoleCustomer, []accounts.Role{accounts.RoleCustomer}, 204, ""},
		{"admin denied", accounts.RoleAdmin, []accounts.Role{accounts.RoleCustomer}, 403, "account_forbidden"},
		{"multiple roles", accounts.RoleAdmin, []accounts.Role{accounts.RoleCustomer, accounts.RoleAdmin}, 204, ""},
		{"no principal", "", []accounts.Role{accounts.RoleAdmin}, 401, "unauthorized"},
		{"no roles", accounts.RoleAdmin, nil, 403, "account_forbidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.role != "" {
				req = req.WithContext(utils.WithPrincipal(req.Context(), domain.Principal{Role: tc.role}))
			}
			w := httptest.NewRecorder()
			httpapi.RequireRole(tc.allowed...)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.status != 204 {
					t.Error("unauthorized handler invocation")
				}
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(w, req)
			assertAuthResponse(t, w, tc.status, tc.code)
		})
	}
}

func assertAuthResponse(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unexpected status or cookie mutation: %d", w.Code)
	}
	if code == "" {
		return
	}
	var body struct {
		Code    string
		Message string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != code || body.Message == "" || body.Message == "private storage detail" {
		t.Fatalf("unexpected error body: %s", w.Body.String())
	}
	if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing error response headers")
	}
}

func TestAuthenticateRejectsDuplicateAccessCookie(t *testing.T) {
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/me", nil)
	req.Header.Set("Cookie", "access_token=first; access_token=second")
	w := httptest.NewRecorder()
	httpapi.Authenticate(nil, cookies)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("duplicate cookie reached handler")
	})).ServeHTTP(w, req)
	assertAuthResponse(t, w, http.StatusUnauthorized, "unauthorized")
}
