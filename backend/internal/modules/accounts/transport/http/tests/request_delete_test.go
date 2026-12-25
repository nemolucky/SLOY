package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
)

type requestDeleteFunc func(context.Context, auth.RequestDeleteInput) (*auth.RegisterOutput, error)

func (f requestDeleteFunc) RequestDelete(ctx context.Context, input auth.RequestDeleteInput) (*auth.RegisterOutput, error) {
	return f(ctx, input)
}

func TestRequestDelete(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		principal  bool
		err        error
		status     int
	}{
		{name: "accepted", principal: true, status: 202},
		{name: "no principal", status: 401},
		{name: "client supplied email", body: `{"email":"other@example.test"}`, principal: true, status: 400},
		{name: "limited", principal: true, err: &auth.RateLimitError{RetryAfter: 1500 * time.Millisecond}, status: 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := authdomain.Principal{AccountID: uuid.New(), SessionID: uuid.New()}
			id := uuid.New()
			calls := 0
			handler := httpapi.RequestDelete(requestDeleteFunc(func(_ context.Context, input auth.RequestDeleteInput) (*auth.RegisterOutput, error) {
				calls++
				if input.AccountID != p.AccountID || input.SessionID != p.SessionID || input.IP != netip.MustParseAddr("192.0.2.3") {
					t.Fatal("wrong account, session or peer IP")
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &auth.RegisterOutput{ChallengeID: id, ExpiresIn: 300, ResendAfter: 60}, nil
			}))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts/me/delete", strings.NewReader(tc.body))
			req.RemoteAddr = "192.0.2.3:1234"
			req.Header.Set("X-Forwarded-For", "203.0.113.1")
			if tc.principal {
				req = req.WithContext(utils.WithPrincipal(req.Context(), p))
			}
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != tc.status || res.Header().Get("Cache-Control") != "no-store" || (calls == 1) != (tc.principal && tc.body == "") {
				t.Fatalf("unexpected response: HTTP %d, calls %d", res.Code, calls)
			}
			if tc.status == 202 {
				var got httpapi.ChallengeResponse
				if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got.ChallengeID != id || got.ExpiresIn != 300 || got.ResendAfter != 60 {
					t.Fatal("incorrect challenge response")
				}
			}
			if tc.status == 429 && res.Header().Get("Retry-After") != "2" {
				t.Fatal("incorrect Retry-After")
			}
		})
	}
}
