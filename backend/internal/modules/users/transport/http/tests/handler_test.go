package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

type profiles struct {
	version int64
	id      uuid.UUID
	update  usecase.ProfileUpdate
	err     error
}

func (p *profiles) GetProfile(_ context.Context, id uuid.UUID) (*domain.Profile, error) {
	p.id = id
	return &domain.Profile{ID: id}, p.err
}

func (p *profiles) UpdateProfile(ctx context.Context, id uuid.UUID, version int64, update usecase.ProfileUpdate) (*domain.Profile, error) {
	p.update = update
	p.version = version
	profile, err := p.GetProfile(ctx, id)
	profile.FirstName = update.FirstName.Value
	return profile, err
}

func TestProfileHandlers(t *testing.T) {
	for _, tc := range []struct {
		name, method, body, contentType string
		noPrincipal, noContentType      bool
		emptyUpdate                     bool
		err                             error
		status                          int
		code                            string
	}{
		{name: "get", method: http.MethodGet, status: 200},
		{name: "patch", body: `{"first_name":"Анна","phone":null}`, status: 200},
		{name: "empty", body: "{}", emptyUpdate: true, err: domain.ErrInvalidProfile, status: 400, code: "invalid_request"},
		{name: "null body", body: "null", emptyUpdate: true, err: domain.ErrInvalidProfile, status: 400, code: "invalid_request"},
		{name: "unknown", body: `{"id":"other"}`, status: 400, code: "invalid_request"},
		{name: "malformed", body: `{"first_name":`, status: 400, code: "invalid_request"},
		{name: "trailing data", body: `{"first_name":"Анна"} {}`, status: 400, code: "invalid_request"},
		{name: "wrong type", body: `{"phone":123}`, status: 400, code: "invalid_request"},
		{name: "oversize", body: `{"first_name":"Анна"}` + strings.Repeat(" ", 4096), status: 400, code: "invalid_request"},
		{name: "unsupported media", body: "{}", contentType: "text/plain", status: 415, code: "unsupported_media_type"},
		{name: "missing media", body: "{}", noContentType: true, status: 415, code: "unsupported_media_type"},
		{name: "unauthenticated", noPrincipal: true, status: 401, code: "unauthorized"},
		{name: "stale profile principal", body: `{"first_name":"Анна"}`, err: accounts.ErrAccountStateConflict, status: 401, code: "unauthorized"},
		{name: "invalid profile", body: `{"phone":"bad"}`, err: domain.ErrInvalidProfile, status: 400, code: "invalid_request"},
		{name: "not found", method: http.MethodGet, err: fmt.Errorf("wrapped: %w", domain.ErrProfileNotFound), status: 404, code: "not_found"},
		{name: "unavailable", method: http.MethodGet, err: usecase.ErrRepositoryUnavailable, status: 503, code: "service_unavailable"},
		{name: "internal", method: http.MethodGet, err: errors.New("private SQL detail"), status: 500, code: "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.New()
			p := &profiles{err: tc.err}
			handler := httpapi.NewHandler(p)
			method := tc.method
			if method == "" {
				method = http.MethodPatch
			}
			req := httptest.NewRequest(method, "/api/v1/users/me?id="+uuid.NewString(), strings.NewReader(tc.body))
			contentType := tc.contentType
			if contentType == "" {
				contentType = "application/json"
			}
			if !tc.noContentType {
				req.Header.Set("Content-Type", contentType)
			}
			if !tc.noPrincipal {
				req = req.WithContext(middleware.WithPrincipal(req.Context(), auth.Principal{AccountID: id, AuthVersion: 7}))
			}
			w := httptest.NewRecorder()
			if method == http.MethodGet {
				handler.Me(w, req)
			} else {
				handler.PatchMe(w, req)
			}
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d headers=%v body=%s", w.Code, w.Header(), w.Body)
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.code != "" {
				if body["code"] != tc.code || strings.Contains(w.Body.String(), "private SQL detail") {
					t.Fatalf("unexpected error: %s", w.Body)
				}
				if tc.emptyUpdate && (p.id != id || p.version != 7 || !p.update.Empty() || body["message"] != "Invalid request") {
					t.Fatalf("empty PATCH contract: id=%v update=%+v body=%s", p.id, p.update, w.Body)
				}
				if tc.err == nil && p.id != uuid.Nil {
					t.Fatal("invalid request reached use case")
				}
				return
			}
			if p.id != id || body["id"] != id.String() || len(body) != 8 {
				t.Fatalf("unexpected profile: %s", w.Body)
			}
			for _, field := range []string{"last_name", "middle_name", "phone", "telegram"} {
				if value, ok := body[field]; !ok || value != nil {
					t.Fatalf("expected null for %s", field)
				}
			}
			if method == http.MethodPatch {
				if p.version != 7 {
					t.Fatal("auth_version did not reach the use case")
				}
				if !p.update.FirstName.Set || p.update.FirstName.Value == nil || *p.update.FirstName.Value != "Анна" ||
					!p.update.Phone.Set || p.update.Phone.Value != nil || p.update.LastName.Set || body["first_name"] != "Анна" {
					t.Fatalf("unexpected patch: %+v response=%s", p.update, w.Body)
				}
			}
		})
	}
}
