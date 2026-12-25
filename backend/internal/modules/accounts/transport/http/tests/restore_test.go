package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type restoreRequester func(context.Context, auth.RequestRestoreInput) (*auth.RegisterOutput, error)

func (f restoreRequester) RequestRestore(ctx context.Context, input auth.RequestRestoreInput) (*auth.RegisterOutput, error) {
	return f(ctx, input)
}

func TestRequestRestore(t *testing.T) {
	const trusted = "https://app.example.test"
	valid := `{"email":"owner@example.test"}`
	for _, tc := range []struct {
		name, origin, contentType, body string
		err                             error
		want                            int
		calls                           bool
	}{
		{"public", trusted, "application/json", valid, nil, 202, true},
		{"rate limit", trusted, "application/json", valid, &auth.RateLimitError{RetryAfter: time.Minute}, 429, true},
		{"bad origin", "https://other.example.test", "application/json", valid, nil, 403, false},
		{"bad type", trusted, "text/plain", valid, nil, 400, false},
		{"bad body", trusted, "application/json", `{"email":null}`, nil, 400, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts/restore", strings.NewReader(tc.body))
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Content-Type", tc.contentType)
			req.Header.Set("X-Forwarded-For", "203.0.113.1")
			req.RemoteAddr = "192.0.2.3:1234"
			called := false
			handler := httpapi.RequestRestore(restoreRequester(func(_ context.Context, input auth.RequestRestoreInput) (*auth.RegisterOutput, error) {
				called = true
				if input.Email != "owner@example.test" || input.IP != netip.MustParseAddr("192.0.2.3") {
					t.Fatal("incorrect restore input")
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &auth.RegisterOutput{ChallengeID: uuid.New(), ExpiresIn: 300, ResendAfter: 60}, nil
			}))
			w := httptest.NewRecorder()
			authhttp.RequireOrigin([]string{trusted})(authhttp.RequireJSON(handler)).ServeHTTP(w, req)
			if w.Code != tc.want || called != tc.calls || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected HTTP %d (called=%t)", w.Code, called)
			}
			if w.Code == 429 && w.Header().Get("Retry-After") != "60" {
				t.Fatal("missing Retry-After")
			}
		})
	}
}
