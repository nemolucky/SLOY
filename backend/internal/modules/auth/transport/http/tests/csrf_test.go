package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
)

type csrfValidatorFunc func(context.Context, uuid.UUID, uuid.UUID, domain.Secret) error

func (f csrfValidatorFunc) ValidateCSRF(ctx context.Context, accountID, sessionID uuid.UUID, token domain.Secret) error {
	return f(ctx, accountID, sessionID, token)
}

func TestRequireCSRF(t *testing.T) {
	failure := errors.New("Redis unavailable")
	for _, tc := range []struct {
		name, method, header string
		principal            bool
		err                  error
		status               int
		code                 string
	}{
		{"GET", "GET", "", false, nil, 204, ""},
		{"HEAD", "HEAD", "", false, nil, 204, ""},
		{"OPTIONS", "OPTIONS", "", false, nil, 204, ""},
		{"POST", "POST", "fixture", true, nil, 204, ""},
		{"PUT", "PUT", "fixture", true, nil, 204, ""},
		{"PATCH", "PATCH", "fixture", true, nil, 204, ""},
		{"DELETE", "DELETE", "fixture", true, nil, 204, ""},
		{"no principal", "POST", "fixture", false, nil, 401, "unauthorized"},
		{"no header", "POST", "", true, nil, 403, "csrf_invalid"},
		{"wrong token", "PATCH", "fixture", true, domain.ErrInvalidCSRFToken, 403, "csrf_invalid"},
		{"revoked", "PUT", "fixture", true, domain.ErrSessionNotFound, 401, "unauthorized"},
		{"expired", "POST", "fixture", true, domain.ErrSessionExpired, 401, "unauthorized"},
		{"foreign", "POST", "fixture", true, domain.ErrSessionAccountMismatch, 401, "unauthorized"},
		{"unavailable", "DELETE", "fixture", true, failure, 503, "service_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := domain.Principal{AccountID: uuid.New(), SessionID: uuid.New()}
			req := httptest.NewRequest(tc.method, "/?csrf_token=fixture", strings.NewReader("csrf_token=fixture"))
			req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "fixture"})
			if tc.principal {
				req = req.WithContext(utils.WithPrincipal(req.Context(), p))
			}
			if tc.header != "" {
				req.Header.Set(httpapi.CSRFHeader, tc.header)
			}
			var checks, handled int
			m := httpapi.RequireCSRF(csrfValidatorFunc(func(_ context.Context, id, sid uuid.UUID, token domain.Secret) error {
				checks++
				if id != p.AccountID || sid != p.SessionID || token != "fixture" {
					t.Fatal("wrong validation input")
				}
				return tc.err
			}))
			w := httptest.NewRecorder()
			m(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				handled++
				w.WriteHeader(204)
			})).ServeHTTP(w, req)
			if w.Code != tc.status || (tc.code != "" && !strings.Contains(w.Body.String(), tc.code)) ||
				(handled == 1) != (tc.status == 204) || (checks == 1) != (tc.header != "" && tc.principal) {
				t.Fatalf("status %d, handled %d, validations %d", w.Code, handled, checks)
			}
		})
	}
}

func TestRequireOriginAndJSON(t *testing.T) {
	const trusted = "https://app.example:8443"
	for _, tc := range []struct {
		name, method, origin, referer, contentType string
		status                                     int
	}{
		{"trusted", "POST", trusted, "", "application/json", 204},
		{"parameters", "POST", trusted, "", "application/json; charset=utf-8", 204},
		{"non JSON", "POST", trusted, "", "text/plain", 400},
		{"missing content type", "POST", trusted, "", "", 400},
		{"other origin", "POST", "https://other.example:8443", trusted, "application/json", 403},
		{"null", "POST", "null", trusted, "application/json", 403},
		{"suffix", "POST", trusted + ".evil.example", "", "application/json", 403},
		{"similar host", "POST", "https://app.example.evil:8443", "", "application/json", 403},
		{"scheme", "POST", "http://app.example:8443", "", "application/json", 403},
		{"port", "POST", "https://app.example", "", "application/json", 403},
		{"referer", "POST", "", trusted + "/page?q=1,2", "application/json", 204},
		{"foreign referer", "POST", "", "https://evil.example/?next=" + trusted, "application/json", 403},
		{"no headers", "POST", "", "", "application/json", 403},
		{"GET", "GET", "", "", "", 204},
		{"HEAD", "HEAD", "", "", "", 204},
		{"OPTIONS", "OPTIONS", "", "", "", 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, trusted+"/", nil)
			for header, value := range map[string]string{"Origin": tc.origin, "Referer": tc.referer, "Content-Type": tc.contentType} {
				if value != "" {
					req.Header.Set(header, value)
				}
			}
			next := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
			if tc.method == "POST" {
				next = httpapi.RequireJSON(next)
			}
			w := httptest.NewRecorder()
			httpapi.RequireOrigin([]string{trusted})(next).ServeHTTP(w, req)
			if w.Code != tc.status || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("unexpected status or CORS header: %d", w.Code)
			}
		})
	}
}

type csrfTokenGetterFunc func(context.Context, domain.Secret, domain.Secret) (domain.Secret, error)

func (f csrfTokenGetterFunc) GetCSRFToken(ctx context.Context, a, r domain.Secret) (domain.Secret, error) {
	return f(ctx, a, r)
}

func TestGetCSRFToken(t *testing.T) {
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{
		{nil, 200}, {domain.ErrSessionNotFound, 401}, {errors.New("store unavailable"), 503},
	} {
		req := httptest.NewRequest("GET", "/api/v1/auth/csrf", nil)
		req.Header.Set("Origin", "https://evil.example")
		req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: "access"})
		req.AddCookie(&http.Cookie{Name: httpcookies.RefreshCookieName, Value: "refresh"})
		w := httptest.NewRecorder()
		httpapi.GetCSRFToken(csrfTokenGetterFunc(func(_ context.Context, a, r domain.Secret) (domain.Secret, error) {
			if a != "access" || r != "refresh" {
				t.Fatal("cookies not forwarded")
			}
			return "fixture", tc.err
		}), cookies).ServeHTTP(w, req)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Set-Cookie") != "" ||
			(w.Body.String() == "{\"csrf_token\":\"fixture\"}\n") != (tc.err == nil) {
			t.Fatalf("unexpected response for status %d", tc.status)
		}
	}
}

func TestGetCSRFTokenRejectsAmbiguousCookies(t *testing.T) {
	cookies, err := httpcookies.New(false, "lax")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{httpcookies.AccessCookieName, httpcookies.RefreshCookieName} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf", nil)
		req.Header.Add("Cookie", name+"=first")
		req.Header.Add("Cookie", name+"=second")
		w := httptest.NewRecorder()
		httpapi.GetCSRFToken(nil, cookies).ServeHTTP(w, req)
		assertAuthResponse(t, w, http.StatusUnauthorized, "unauthorized")
	}
}
