package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
)

type confirmDeleteFunc func(context.Context, auth.ConfirmDeleteInput) error

func (f confirmDeleteFunc) ConfirmDelete(ctx context.Context, input auth.ConfirmDeleteInput) error {
	return f(ctx, input)
}

func TestConfirmDelete(t *testing.T) {
	cookies, err := httpcookies.New(true, "lax")
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	valid := `{"challenge_id":"` + id.String() + `","code":"012345"}`
	for _, tc := range []struct {
		name, body string
		principal  bool
		err        error
		want       int
		wantCalls  bool
	}{
		{"success", valid, true, nil, 204, true},
		{"no principal", valid, false, nil, 401, false},
		{"untrusted ID", strings.TrimSuffix(valid, "}") + `,"account_id":"other"}`, true, nil, 400, false},
		{"trailing data", valid + "{}", true, nil, 400, false},
		{"bad OTP", valid, true, authdomain.ErrInvalidOTP, 400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := authdomain.Principal{AccountID: uuid.New(), SessionID: uuid.New()}
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/accounts/me", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.principal {
				req = req.WithContext(utils.WithPrincipal(req.Context(), p))
			}
			called := false
			w := httptest.NewRecorder()
			httpapi.ConfirmDelete(confirmDeleteFunc(func(_ context.Context, got auth.ConfirmDeleteInput) error {
				called = true
				if got.AccountID != p.AccountID || got.SessionID != p.SessionID || got.ChallengeID != id || got.Code != "012345" {
					t.Fatal("wrong confirmation input")
				}
				return tc.err
			}), cookies).ServeHTTP(w, req)
			if w.Code != tc.want || called != tc.wantCalls || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected HTTP %d (called=%t)", w.Code, called)
			}
			cleared := w.Result().Cookies()
			if w.Code == 204 {
				if w.Body.Len() != 0 || len(cleared) != 2 || cleared[0].Name != httpcookies.AccessCookieName ||
					cleared[1].Name != httpcookies.RefreshCookieName || cleared[1].Path != "/api/v1/auth" ||
					cleared[0].MaxAge != -1 || cleared[1].MaxAge != -1 {
					t.Fatal("204 must clear both cookies and have no body")
				}
			} else if len(cleared) != 0 {
				t.Fatal("failed confirmation cleared cookies")
			}
		})
	}
}
