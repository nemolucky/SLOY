package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	usersdomain "github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	usershttp "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/docs"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	baskethttp "github.com/nemolucky/SLOY/backend/internal/modules/basket/transport/http"
	cataloghttp "github.com/nemolucky/SLOY/backend/internal/modules/catalog/transport/http"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

const allowedOrigin = "https://shop.example.test"

type routeAuth interface {
	authhttp.UseCase
	accountshttp.AuthUseCase
	middleware.Authenticator
	middleware.CSRFValidator
}

func testRouter(t *testing.T, auth routeAuth, accounts accountshttp.UseCase, readiness func(context.Context) error) *chi.Mux {
	t.Helper()
	return testRouterWithBasket(t, auth, accounts, readiness, nil)
}

func testRouterWithBasket(t *testing.T, auth routeAuth, accounts accountshttp.UseCase, readiness func(context.Context) error, basket baskethttp.UseCase) *chi.Mux {
	t.Helper()
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	return newRouter(readiness, &authHTTP{
		handler: authhttp.NewHandler(auth, cookies), requireOrigin: middleware.RequireOrigin([]string{allowedOrigin}),
		authenticate: middleware.Authenticate(auth, cookies), requireCSRF: middleware.RequireCSRF(auth),
	}, accountshttp.NewHandler(accounts, auth, cookies), usershttp.NewHandler(&routeFixture{}), imageshttp.NewHandler(nil, slog.Default()), cataloghttp.NewHandler(nil, nil, 1024, 1, slog.Default()), baskethttp.NewHandler(basket, slog.Default()), nil)
}

type routeFixture struct {
	last      string
	mutations int
}

func (f *routeFixture) challenge(op string) (*auth.RegisterOutput, error) {
	f.last = op
	return &auth.RegisterOutput{ChallengeID: uuid.New(), ExpiresIn: 300, ResendAfter: 60}, nil
}

func (f *routeFixture) Register(context.Context, auth.RegisterInput) (*auth.RegisterOutput, error) {
	return f.challenge("register")
}
func (f *routeFixture) Login(context.Context, auth.LoginInput) (*auth.LoginOutput, error) {
	return f.challenge("login")
}
func (f *routeFixture) Verify(context.Context, auth.VerifyInput) (*auth.VerifyOutput, error) {
	f.last = "verify"
	return nil, domain.ErrInvalidOTP
}
func (f *routeFixture) Refresh(context.Context, auth.RefreshInput) (*domain.TokenPair, error) {
	f.last = "refresh"
	return &domain.TokenPair{AccessToken: "access", RefreshToken: "refresh", AccessExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour)}, nil
}
func (f *routeFixture) Logout(context.Context, auth.LogoutInput) error { f.last = "logout"; return nil }
func (f *routeFixture) GetCSRFToken(context.Context, domain.Secret, domain.Secret) (domain.Secret, error) {
	f.last = "csrf"
	return "fixture-csrf", nil
}
func (f *routeFixture) RequestRestore(context.Context, auth.RequestRestoreInput) (*auth.RegisterOutput, error) {
	return f.challenge("restore")
}
func (f *routeFixture) RequestDelete(context.Context, auth.RequestDeleteInput) (*auth.RegisterOutput, error) {
	f.mutations++
	return f.challenge("requestDelete")
}
func (f *routeFixture) ConfirmDelete(context.Context, auth.ConfirmDeleteInput) error {
	f.last = "confirmDelete"
	f.mutations++
	return nil
}
func (f *routeFixture) Me(_ context.Context, id uuid.UUID) (*accounts.Account, error) {
	f.last = "me"
	email := "owner@example.test"
	return &accounts.Account{ID: id, Email: &email, Role: accounts.RoleCustomer, Status: accounts.StatusActive}, nil
}
func (f *routeFixture) Authenticate(_ context.Context, token domain.Secret) (*domain.Principal, error) {
	role := accounts.Role(token)
	if role != accounts.RoleCustomer && role != accounts.RoleAdmin && role != "other" {
		return nil, domain.ErrInvalidToken
	}
	return &domain.Principal{AccountID: uuid.New(), SessionID: uuid.New(), Role: role}, nil
}
func (f *routeFixture) ValidateCSRF(_ context.Context, _, _ uuid.UUID, token domain.Secret) error {
	if token != "fixture-csrf" {
		return domain.ErrInvalidCSRFToken
	}
	return nil
}

func browserRequest(method, path, body, origin, access, refresh, csrf string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if access != "" {
		req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: access})
	}
	if refresh != "" {
		req.AddCookie(&http.Cookie{Name: httpcookies.RefreshCookieName, Value: refresh})
	}
	if csrf != "" {
		req.Header.Set(middleware.CSRFHeader, csrf)
	}
	return req
}

func (f *routeFixture) GetProfile(_ context.Context, id uuid.UUID) (*usersdomain.Profile, error) {
	return &usersdomain.Profile{ID: id}, nil
}

func (f *routeFixture) UpdateProfile(_ context.Context, id uuid.UUID, _ int64, update users.ProfileUpdate) (*usersdomain.Profile, error) {
	return &usersdomain.Profile{ID: id, FirstName: update.FirstName.Value}, nil
}

func TestApplicationRoutes(t *testing.T) {
	f := &routeFixture{}
	router := testRouter(t, f, f, nil)
	otp := fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, uuid.NewString())
	email := `{"email":"owner@example.test"}`
	for _, tc := range []struct {
		method, path, body, access, refresh, csrf, operation string
		want                                                 int
	}{
		{"POST", "/auth/register", email, "", "", "", "register", 200},
		{"POST", "/auth/login", email, "", "", "", "login", 200},
		{"POST", "/auth/verify", otp, "", "", "", "verify", 400},
		{"POST", "/auth/refresh", "", "", "refresh", "fixture-csrf", "refresh", 204},
		{"POST", "/auth/logout", "", "", "refresh", "fixture-csrf", "logout", 204},
		{"GET", "/auth/csrf", "", "", "refresh", "", "csrf", 200},
		{"POST", "/accounts/restore", email, "", "", "", "restore", 202},
		{"GET", "/accounts/me", "", "customer", "", "", "me", 200},
		{"GET", "/accounts/me", "", "admin", "", "", "me", 200},
		{"POST", "/accounts/me/delete", "", "admin", "", "fixture-csrf", "requestDelete", 202},
		{"DELETE", "/accounts/me", otp, "customer", "", "fixture-csrf", "confirmDelete", 204},
	} {
		t.Run(tc.operation+"/"+tc.access, func(t *testing.T) {
			f.last = ""
			w := httptest.NewRecorder()
			origin := ""
			if tc.method != "GET" {
				origin = allowedOrigin
			}
			router.ServeHTTP(w, browserRequest(tc.method, "/api/v1"+tc.path, tc.body, origin, tc.access, tc.refresh, tc.csrf))
			if w.Code != tc.want || f.last != tc.operation || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("HTTP %d, reached %q, want %d %q", w.Code, f.last, tc.want, tc.operation)
			}
		})
	}
}

func TestApplicationRouteGuards(t *testing.T) {
	f := &routeFixture{}
	router := testRouter(t, f, f, nil)
	otp := fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, uuid.NewString())
	for _, tc := range []struct {
		name, method, path, body, origin, access, csrf, code string
		want                                                 int
	}{
		{"users GET requires access", "GET", "/users/me", "", "", "", "", "unauthorized", 401},
		{"users PATCH requires access", "PATCH", "/users/me", `{"first_name":"Anna"}`, allowedOrigin, "", "", "unauthorized", 401},
		{"users PATCH requires CSRF", "PATCH", "/users/me", `{"first_name":"Anna"}`, allowedOrigin, "customer", "", "csrf_invalid", 403},
		{"users GET without CSRF", "GET", "/users/me", "", "", "customer", "", "", 200},
		{"users PATCH with CSRF", "PATCH", "/users/me", `{"first_name":"Anna"}`, allowedOrigin, "customer", "fixture-csrf", "", 200},
		{"unauthenticated get", "GET", "/accounts/me", "", "", "", "", "unauthorized", 401},
		{"unauthenticated request delete", "POST", "/accounts/me/delete", "", allowedOrigin, "", "", "unauthorized", 401},
		{"unauthenticated confirm delete", "DELETE", "/accounts/me", otp, allowedOrigin, "", "", "unauthorized", 401},
		{"role required", "GET", "/accounts/me", "", "", "other", "", "account_forbidden", 403},
		{"missing CSRF request", "POST", "/accounts/me/delete", "", allowedOrigin, "customer", "", "csrf_invalid", 403},
		{"missing CSRF confirmation", "DELETE", "/accounts/me", otp, allowedOrigin, "customer", "", "csrf_invalid", 403},
		{"forged origin", "DELETE", "/accounts/me", otp, "https://other.example.test", "customer", "fixture-csrf", "origin_not_allowed", 403},
		{"missing origin", "POST", "/auth/register", `{"email":"owner@example.test"}`, "", "", "", "origin_not_allowed", 403},
		{"missing JSON type", "POST", "/accounts/restore", "", "" + allowedOrigin, "", "", "invalid_request", 400},
		{"not found", "GET", "/accounts/unknown", "", "", "", "", "", 404},
		{"wrong method", "PUT", "/accounts/me", "", "", "", "", "", 405},
		{"wrong safe method", "OPTIONS", "/auth/login", "", "", "", "", "", 405},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := browserRequest(tc.method, "/api/v1"+tc.path, tc.body, tc.origin, tc.access, "", tc.csrf)
			req.Header.Set("X-Forwarded-Host", "shop.example.test")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want || (tc.code != "" && !strings.Contains(w.Body.String(), tc.code)) || f.mutations != 0 || f.last != "" {
				t.Fatalf("unexpected status %d, reached %q, mutations %d, response %s", w.Code, f.last, f.mutations, w.Body.String())
			}
		})
	}
}

func TestOpenAPIRoutesMatchApplication(t *testing.T) {
	f := &routeFixture{}
	router := testRouter(t, f, f, nil)
	seen := map[string]bool{}
	if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		key := method + " " + path
		if seen[key] {
			return fmt.Errorf("duplicate route %s", key)
		}
		seen[key] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := docs.WriteSpec(&raw); err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	count := 0
	ids := map[string]bool{}
	for path, methods := range spec.Paths {
		for method, raw := range methods {
			key := strings.ToUpper(method) + " " + path
			if !seen[key] {
				t.Fatalf("documented route missing: %s", key)
			}
			delete(seen, key)
			if strings.HasPrefix(path, "/api/v1/") {
				count++
				var op struct {
					ID string `json:"operationId"`
				}
				if err := json.Unmarshal(raw, &op); err != nil || op.ID == "" || ids[op.ID] {
					t.Fatalf("missing or duplicate operationId on %s", key)
				}
				ids[op.ID] = true
			}
		}
	}
	if len(seen) != 0 || count != 31 {
		t.Fatalf("unmatched routes: %v, business operations: %d", seen, count)
	}
}

type sessionFixture struct {
	auth.SessionsRepository
	session *domain.Session
}

func (s *sessionFixture) GetByID(_ context.Context, id uuid.UUID) (*domain.Session, error) {
	if s.session == nil || s.session.ID != id {
		return nil, domain.ErrSessionNotFound
	}
	copy := *s.session
	return &copy, nil
}
func (s *sessionFixture) Rotate(_ context.Context, in auth.SessionRotation) error {
	if s.session.RefreshTokenHash != in.CurrentHash {
		return domain.ErrRefreshTokenMismatch
	}
	s.session.RefreshTokenHash = in.NewHash
	s.session.ExpiresAt = in.ExpiresAt
	return nil
}
func (s *sessionFixture) RevokeAuthenticated(_ context.Context, id, owner uuid.UUID, hash, csrf domain.Secret) error {
	if s.session.ID != id || s.session.AccountID != owner || s.session.RefreshTokenHash != hash || s.session.CSRFToken != csrf {
		return domain.ErrInvalidToken
	}
	s.session = nil
	return nil
}

type accountFixture struct {
	auth.AccountStore
	account *accounts.Account
}

func (a accountFixture) GetByID(_ context.Context, id uuid.UUID) (*accounts.Account, error) {
	if a.account.ID != id {
		return nil, accounts.ErrAccountNotFound
	}
	return a.account, nil
}

func TestSessionRoutesWorkWithExpiredAccess(t *testing.T) {
	jwt, err := token.NewManager(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "router-test", "router-api", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	email := "owner@example.test"
	account := &accounts.Account{ID: uuid.New(), Email: &email, Role: accounts.RoleCustomer, Status: accounts.StatusActive, AuthVersion: 1}
	now := time.Now().Add(-2 * time.Minute)
	pair, err := jwt.IssueTokenPair(account.ID, uuid.New(), account.Role, now)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := jwt.ValidateRefreshToken(pair.RefreshToken, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sessions := &sessionFixture{session: &domain.Session{ID: claims.SessionID, AccountID: account.ID, AuthVersion: 1,
		RefreshTokenHash: token.HashRefreshToken(pair.RefreshToken), CSRFToken: "fixture-csrf", ExpiresAt: claims.ExpiresAt}}
	deps, cfg := testutil.AuthFixture(t)
	deps.AccountStore, deps.Tokens, deps.Sessions = accountFixture{account: account}, jwt, sessions
	u, err := auth.New(deps, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router := testRouter(t, u, &routeFixture{}, nil)
	request := func(method, path, refresh, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, browserRequest(method, path, "", allowedOrigin, string(pair.AccessToken), refresh, csrf))
		return w
	}
	csrf := request("GET", "/api/v1/auth/csrf", string(pair.RefreshToken), "")
	if csrf.Code != 200 || !strings.Contains(csrf.Body.String(), "fixture-csrf") {
		t.Fatalf("csrf via refresh: HTTP %d", csrf.Code)
	}
	refreshed := request("POST", "/api/v1/auth/refresh", string(pair.RefreshToken), "fixture-csrf")
	set := refreshed.Result().Cookies()
	if refreshed.Code != 204 || len(set) != 2 || set[1].Name != httpcookies.RefreshCookieName {
		t.Fatalf("refresh with expired access: HTTP %d", refreshed.Code)
	}
	loggedOut := request("POST", "/api/v1/auth/logout", set[1].Value, "fixture-csrf")
	cleared := loggedOut.Result().Cookies()
	if loggedOut.Code != 204 || len(cleared) != 2 || cleared[0].MaxAge != -1 || cleared[1].MaxAge != -1 || sessions.session != nil {
		t.Fatalf("logout with expired access: HTTP %d", loggedOut.Code)
	}
}
