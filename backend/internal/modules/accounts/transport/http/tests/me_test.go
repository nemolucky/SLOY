package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

type meReaderFunc func(context.Context, uuid.UUID) (*domain.Account, error)

func (f meReaderFunc) Me(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return f(ctx, id)
}

func TestMe(t *testing.T) {
	for _, tc := range []struct {
		name      string
		role      domain.Role
		principal bool
		err       error
		status    int
		code      string
	}{
		{"customer", domain.RoleCustomer, true, nil, 200, ""},
		{"admin", domain.RoleAdmin, true, nil, 200, ""},
		{"no principal", "", false, nil, 401, "unauthorized"},
		{"missing", "", true, domain.ErrAccountNotFound, 401, "unauthorized"},
		{"deleted", "", true, domain.ErrAccountDeleted, 401, "unauthorized"},
		{"anonymized", "", true, domain.ErrAccountAnonymized, 401, "unauthorized"},
		{"blocked", "", true, domain.ErrAccountBlocked, 403, "account_forbidden"},
		{"PostgreSQL unavailable", "", true, fmt.Errorf("%w: private DB detail", usecase.ErrRepositoryUnavailable), 503, "service_unavailable"},
		{"unexpected", "", true, errors.New("private DB detail"), 500, "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, otherID := uuid.New(), uuid.NewString()
			email := "owner@example.test"
			created := time.Date(2026, 12, 24, 17, 0, 0, 0, time.FixedZone("fixture", 3*3600))
			updated := created.Add(time.Minute)
			called := false
			handler := httpapi.NewHandler(meReaderFunc(func(_ context.Context, gotID uuid.UUID) (*domain.Account, error) {
				called = true
				if gotID != id {
					t.Fatal("account ID must come from Principal")
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &domain.Account{ID: id, Email: &email, Role: tc.role, Status: domain.StatusActive, CreatedAt: created, UpdatedAt: updated}, nil
			}), nil, nil).Me
			req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/me?account_id="+otherID, strings.NewReader(`{"account_id":"`+otherID+`"}`))
			req.Header.Set("X-Account-ID", otherID)
			if tc.principal {
				req = req.WithContext(middleware.WithPrincipal(req.Context(), authdomain.Principal{AccountID: id, SessionID: uuid.New(), Role: tc.role}))
			}
			res := httptest.NewRecorder()
			handler(res, req)
			if res.Code != tc.status || res.Header().Get("Cache-Control") != "no-store" ||
				res.Header().Get("Content-Type") != "application/json" || called != tc.principal {
				t.Fatalf("unexpected response: HTTP %d, handler called %t", res.Code, called)
			}
			var body map[string]string
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.status != http.StatusOK {
				if body["code"] != tc.code || len(body) != 2 || strings.Contains(res.Body.String(), "private DB detail") {
					t.Fatal("unexpected public error")
				}
				return
			}
			want := map[string]string{
				"id": id.String(), "email": email, "role": string(tc.role), "status": "active",
				"created_at": "2026-12-24T14:00:00Z", "updated_at": "2026-12-24T14:01:00Z",
			}
			if !maps.Equal(body, want) {
				t.Fatal("unexpected account fields")
			}
		})
	}
}
