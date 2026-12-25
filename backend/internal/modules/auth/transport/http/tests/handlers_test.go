package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
)

type authStub struct {
	challenge func(auth.RegisterInput) (*auth.RegisterOutput, error)
	verify    func(auth.VerifyInput) (*auth.VerifyOutput, error)
	refresh   func(auth.RefreshInput) (*domain.TokenPair, error)
	logout    func(auth.LogoutInput) error
	csrf      func(context.Context, domain.Secret, domain.Secret) (domain.Secret, error)
}

func (s authStub) Register(_ context.Context, in auth.RegisterInput) (*auth.RegisterOutput, error) {
	return s.challenge(in)
}
func (s authStub) Login(_ context.Context, in auth.LoginInput) (*auth.LoginOutput, error) {
	return s.challenge(in)
}
func (s authStub) Verify(_ context.Context, in auth.VerifyInput) (*auth.VerifyOutput, error) {
	return s.verify(in)
}
func (s authStub) Refresh(_ context.Context, in auth.RefreshInput) (*domain.TokenPair, error) {
	return s.refresh(in)
}
func (s authStub) Logout(_ context.Context, in auth.LogoutInput) error {
	return s.logout(in)
}
func (s authStub) GetCSRFToken(ctx context.Context, a, r domain.Secret) (domain.Secret, error) {
	return s.csrf(ctx, a, r)
}

func handler(t *testing.T, stub authStub) *httpapi.Handler {
	t.Helper()
	cookies, err := httpcookies.New(true, "lax")
	if err != nil {
		t.Fatal(err)
	}
	return httpapi.NewHandler(stub, cookies)
}

func TestRegisterAndLoginHandlers(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name, body, code string
		err              error
		status           int
		calls            bool
	}{
		{"success", `{"email":"user@example.test"}`, "", nil, 200, true},
		{"malformed", `{"email":`, "invalid_request", nil, 400, false},
		{"oversized", `{"email":"` + strings.Repeat("x", 4096) + `"}`, "invalid_request", nil, 400, false},
		{"extra JSON", `{"email":"user@example.test"}{}`, "invalid_request", nil, 400, false},
		{"invalid email", `{"email":"user@example.test"}`, "invalid_request", auth.ErrInvalidEmail, 400, true},
		{"rate limit", `{"email":"user@example.test"}`, "rate_limited", &auth.RateLimitError{RetryAfter: 1500 * time.Millisecond}, 429, true},
		{"dependency down", `{"email":"user@example.test"}`, "service_unavailable", auth.ErrOTPDeliveryUnavailable, 503, true},
	} {
		for _, action := range []string{"register", "login"} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				called := false
				h := handler(t, authStub{challenge: func(input auth.RegisterInput) (*auth.RegisterOutput, error) {
					called = true
					if input.IP != netip.MustParseAddr("192.0.2.3") || input.Email != "user@example.test" {
						t.Fatal("wrong email or peer IP")
					}
					return &auth.RegisterOutput{ChallengeID: id, ExpiresIn: 300, ResendAfter: 60}, tc.err
				}})
				req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+action, strings.NewReader(tc.body))
				req.Header.Set("X-Forwarded-For", "203.0.113.1")
				req.RemoteAddr = "192.0.2.3:1234"
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				if action == "register" {
					h.Register(w, req)
				} else {
					h.Login(w, req)
				}
				assertAuthResponse(t, w, tc.status, tc.code)
				if called != tc.calls {
					t.Fatal("unexpected usecase call")
				}
				if tc.status == 200 {
					var got httpdto.ChallengeResponse
					if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.ChallengeID != id || got.ExpiresIn != 300 || got.ResendAfter != 60 {
						t.Fatal("invalid challenge response")
					}
				}
				if tc.status == 429 && w.Header().Get("Retry-After") != "2" {
					t.Fatal("wrong Retry-After")
				}
			})
		}
	}
}

func testPair() domain.TokenPair {
	return domain.TokenPair{AccessToken: "access-fixture", RefreshToken: "refresh-fixture",
		AccessExpiresAt: time.Now().Add(10 * time.Minute), RefreshExpiresAt: time.Now().Add(time.Hour)}
}

func assertTokenCookies(t *testing.T, w *httptest.ResponseRecorder, pair domain.TokenPair) {
	t.Helper()
	set := w.Result().Cookies()
	if len(set) != 2 || set[0].Name != httpcookies.AccessCookieName || set[1].Name != httpcookies.RefreshCookieName ||
		set[0].Value != string(pair.AccessToken) || set[1].Value != string(pair.RefreshToken) ||
		!set[0].Expires.Equal(pair.AccessExpiresAt.Truncate(time.Second)) || !set[1].Expires.Equal(pair.RefreshExpiresAt.Truncate(time.Second)) {
		t.Fatal("cookie pair or expiration does not match the issued JWTs")
	}
}

func TestVerifyHandler(t *testing.T) {
	id, cid, email := uuid.New(), uuid.New(), "user@example.test"
	valid := fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, cid.String())
	for _, tc := range []struct {
		name, body, code string
		err              error
		status           int
	}{
		{"success", valid, "", nil, 200},
		{"invalid format", strings.Replace(valid, "012345", "bad", 1), "invalid_request", nil, 400},
		{"client supplied purpose", strings.TrimSuffix(valid, "}") + `,"purpose":"restore"}`, "invalid_request", nil, 400},
		{"invalid OTP", valid, "invalid_otp", domain.ErrInvalidOTP, 400},
		{"restore conflict", valid, "account_state_conflict", accounts.ErrAccountStateConflict, 409},
		{"store unavailable", valid, "service_unavailable", auth.ErrDependencyUnavailable, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := testPair()
			h := handler(t, authStub{verify: func(in auth.VerifyInput) (*auth.VerifyOutput, error) {
				if in.ChallengeID != cid || in.Code != "012345" {
					t.Fatal("invalid request reached Verify")
				}
				return &auth.VerifyOutput{Account: &accounts.Account{ID: id, Email: &email, Role: accounts.RoleCustomer, Status: accounts.StatusActive},
					TokenPair: pair, CSRFToken: "csrf-fixture"}, tc.err
			}})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/verify", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.Verify(w, req)
			if tc.status != http.StatusOK {
				assertAuthResponse(t, w, tc.status, tc.code)
				return
			}
			assertTokenCookies(t, w, pair)
			var body httpdto.VerifyResponse
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" ||
				json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Account.ID != id || body.Account.Email != email ||
				body.CSRFToken != "csrf-fixture" || strings.Contains(w.Body.String(), "access-fixture") ||
				strings.Contains(w.Body.String(), "refresh-fixture") {
				t.Fatal("invalid Verify response")
			}
		})
	}
}

func TestRefreshAndLogout(t *testing.T) {
	for _, tc := range []struct {
		name, code         string
		hasCookie, hasCSRF bool
		err                error
		status             int
	}{
		{"success", "", true, true, nil, 204},
		{"missing cookie", "unauthorized", false, true, nil, 401},
		{"missing CSRF", "csrf_invalid", true, false, nil, 403},
		{"expired JWT", "unauthorized", true, true, domain.ErrTokenExpired, 401},
		{"stale rotation", "unauthorized", true, true, domain.ErrRefreshTokenMismatch, 401},
		{"Redis unavailable", "service_unavailable", true, true, fmt.Errorf("%w: %w", auth.ErrDependencyUnavailable, errors.New("private detail")), 503},
	} {
		for _, action := range []string{"refresh", "logout"} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				pair := testPair()
				verifyInput := func(token, csrf domain.Secret) {
					t.Helper()
					if !tc.hasCookie || !tc.hasCSRF || token != "current-refresh" || csrf != "current-csrf" {
						t.Fatal("invalid request reached usecase")
					}
				}
				h := handler(t, authStub{
					refresh: func(in auth.RefreshInput) (*domain.TokenPair, error) {
						verifyInput(in.RefreshToken, in.CSRFToken)
						return &pair, tc.err
					},
					logout: func(in auth.LogoutInput) error {
						verifyInput(in.RefreshToken, in.CSRFToken)
						return tc.err
					},
				})
				req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+action, nil)
				if tc.hasCookie {
					req.AddCookie(&http.Cookie{Name: httpcookies.RefreshCookieName, Value: "current-refresh"})
				}
				if tc.hasCSRF {
					req.Header.Set(middleware.CSRFHeader, "current-csrf")
				}
				w := httptest.NewRecorder()
				if action == "refresh" {
					h.Refresh(w, req)
				} else {
					h.Logout(w, req)
				}
				if tc.status != 204 {
					assertAuthResponse(t, w, tc.status, tc.code)
					return
				}
				if w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("invalid 204 response")
				}
				if action == "refresh" {
					assertTokenCookies(t, w, pair)
				} else {
					cookies := w.Result().Cookies()
					if len(cookies) != 2 || cookies[0].MaxAge != -1 || cookies[1].MaxAge != -1 {
						t.Fatal("logout did not clear both cookies")
					}
				}
			})
		}
	}
}
