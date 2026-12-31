package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/basket/transport/http"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
)

var _ httpapi.UseCase = (*routeBasket)(nil)

type routeBasket struct {
	calls   int
	account uuid.UUID
}

func (f *routeBasket) view(account uuid.UUID) (basket.View, error) {
	f.calls++
	f.account = account
	return basket.View{SubtotalPrice: new(int64), CheckoutBlockers: []basket.Blocker{basket.EmptyBasket}}, nil
}

func (f *routeBasket) Get(_ context.Context, account uuid.UUID) (basket.View, error) {
	return f.view(account)
}
func (f *routeBasket) Add(_ context.Context, account uuid.UUID, _ *uuid.UUID, _ uuid.UUID, _ int) (basket.View, error) {
	return f.view(account)
}
func (f *routeBasket) SetQuantity(_ context.Context, account uuid.UUID, _ *uuid.UUID, _ uuid.UUID, _ int) (basket.View, error) {
	return f.view(account)
}
func (f *routeBasket) Remove(_ context.Context, account uuid.UUID, _ *uuid.UUID, _ uuid.UUID) (basket.View, error) {
	return f.view(account)
}
func (f *routeBasket) Clear(_ context.Context, account uuid.UUID, _ *uuid.UUID) (basket.View, error) {
	return f.view(account)
}

func TestBasketRouteGuards(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	otherKey := base64.StdEncoding.EncodeToString(append([]byte{1}, make([]byte, 31)...))
	jwt, err := token.NewManager(key, otherKey, "router-test", "router-api", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	account := &accounts.Account{ID: uuid.New(), Role: accounts.RoleCustomer, Status: accounts.StatusActive, AuthVersion: 1}
	session := &authdomain.Session{ID: uuid.New(), AccountID: account.ID, AuthVersion: 1, CSRFToken: "fixture-csrf", ExpiresAt: now.Add(time.Hour)}
	active, err := jwt.IssueTokenPair(account.ID, session.ID, account.Role, now)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := jwt.IssueTokenPair(account.ID, session.ID, account.Role, now.Add(-2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	sessions := &sessionFixture{session: session}
	deps, cfg := testutil.AuthFixture(t)
	deps.AccountStore, deps.Tokens, deps.Sessions = accountFixture{account: account}, jwt, sessions
	authService, err := auth.New(deps, cfg)
	if err != nil {
		t.Fatal(err)
	}
	b := &routeBasket{}
	router := testRouterWithBasket(t, authService, &routeFixture{}, nil, b)
	const product = "/api/v1/basket/items/11111111-1111-4111-8111-111111111111"
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/basket", ""},
		{"POST", "/api/v1/basket/items", `{"product_id":"11111111-1111-4111-8111-111111111111","quantity":1}`},
		{"PATCH", product, `{"quantity":2}`},
		{"DELETE", product, ""},
		{"DELETE", "/api/v1/basket", ""},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request := func(origin, access, csrf, revision, code string, status int) {
				t.Helper()
				b.calls = 0
				r := browserRequest(route.method, route.path, route.body, origin, access, "", csrf)
				r.Header.Set("X-Account-ID", uuid.NewString())
				if revision != "" {
					r.Header.Set("X-Basket-Revision", revision)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body)
				}
				if status == 200 {
					if b.calls != 1 || b.account != account.ID {
						t.Fatalf("use case calls=%d account=%v", b.calls, b.account)
					}
				} else {
					var failure struct{ Code string }
					if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Code != code || b.calls != 0 {
						t.Fatalf("response %s, want code %s and no use case invocation (calls=%d)", w.Body, code, b.calls)
					}
				}
			}
			access := string(active.AccessToken)
			request(allowedOrigin, "", "", "", "unauthorized", 401)
			request(allowedOrigin, string(expired.AccessToken), "", "", "unauthorized", 401)
			sessions.session = nil
			request(allowedOrigin, access, "", "", "unauthorized", 401)
			sessions.session = session
			account.Status = accounts.StatusBlocked
			request(allowedOrigin, access, "", "", "account_forbidden", 403)
			account.Status = accounts.StatusActive
			account.DeletedAt = &now
			request(allowedOrigin, access, "", "", "unauthorized", 401)
			account.DeletedAt = nil
			if route.method == "GET" {
				request("", access, "", "", "", 200)
				return
			}
			request("https://other.example.test", "", "", "", "origin_not_allowed", 403)
			request("", access, "fixture-csrf", "empty", "origin_not_allowed", 403)
			request(allowedOrigin, access, "", "empty", "csrf_invalid", 403)
			request(allowedOrigin, access, "bad", "empty", "csrf_invalid", 403)
			request(allowedOrigin, access, "fixture-csrf", "", "invalid_request", 400)
			request(allowedOrigin, access, "fixture-csrf", "empty", "", 200)
		})
	}
}
