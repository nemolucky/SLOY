package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

const (
	productText  = "11111111-1111-4111-8111-111111111111"
	revisionText = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	itemsPath    = "/basket/items"
	itemPath     = itemsPath + "/" + productText
	addJSON      = `{"product_id":"` + productText + `","quantity":2}`
)

var accountID = uuid.UUID{15: 9}

type call struct {
	method           string
	account, product uuid.UUID
	revision         *uuid.UUID
	quantity         int
}

type basketStub struct {
	view  usecase.View
	err   error
	calls []call
}

func (s *basketStub) record(c call) (usecase.View, error) {
	s.calls = append(s.calls, c)
	return s.view, s.err
}

func (s *basketStub) Get(_ context.Context, account uuid.UUID) (usecase.View, error) {
	return s.record(call{method: "get", account: account})
}

func (s *basketStub) Add(_ context.Context, account uuid.UUID, revision *uuid.UUID, product uuid.UUID, quantity int) (usecase.View, error) {
	return s.record(call{"add", account, product, revision, quantity})
}

func (s *basketStub) SetQuantity(_ context.Context, account uuid.UUID, revision *uuid.UUID, product uuid.UUID, quantity int) (usecase.View, error) {
	return s.record(call{"set", account, product, revision, quantity})
}

func (s *basketStub) Remove(_ context.Context, account uuid.UUID, revision *uuid.UUID, product uuid.UUID) (usecase.View, error) {
	return s.record(call{"remove", account, product, revision, 0})
}

func (s *basketStub) Clear(_ context.Context, account uuid.UUID, revision *uuid.UUID) (usecase.View, error) {
	return s.record(call{method: "clear", account: account, revision: revision})
}

func fixtureRequest(method, path, body string, revisions ...string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	r.Header.Set("X-Account-ID", uuid.NewString())
	for _, value := range revisions {
		r.Header.Add(revisionHeader, value)
	}
	return r.WithContext(middleware.WithPrincipal(r.Context(), auth.Principal{AccountID: accountID}))
}

func serve(s *basketStub, req *http.Request) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	h := NewHandler(s, slog.Default())
	h.RegisterReadRoutes(router)
	h.RegisterMutationRoutes(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func assertReply(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d want %d, headers %v, body %s", w.Code, status, w.Header(), w.Body)
	}
	if code != "" {
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil ||
			body["code"] != code || body["message"] == "" || len(body) != 2 {
			t.Fatalf("error response = %s, want %s", w.Body, code)
		}
	}
}

func TestBasketResponses(t *testing.T) {
	revision, product := uuid.MustParse(revisionText), uuid.MustParse(productText)
	zero, maxPrice := int64(0), int64(9007199254740991)
	empty := usecase.View{SubtotalPrice: &zero, CheckoutBlockers: []usecase.Blocker{usecase.EmptyBasket}}
	unavailable := usecase.View{Revision: &revision, Items: []usecase.ItemView{{ProductID: product, Quantity: 2}},
		TotalQuantity: 2, CheckoutBlockers: []usecase.Blocker{usecase.UnavailableItems}}
	overflow := usecase.View{Revision: &revision, Items: []usecase.ItemView{{ProductID: product, Quantity: 2, IsAvailable: true, UnitPrice: &maxPrice}},
		TotalQuantity: 2, CheckoutBlockers: []usecase.Blocker{usecase.AmountOverflow}}

	for _, tc := range []struct {
		name, method, path, body, header, op string
		product                              uuid.UUID
		qty                                  int
		view                                 usecase.View
	}{
		{"get", "GET", "/basket", "", "", "get", uuid.Nil, 0, empty},
		{"add", "POST", itemsPath, addJSON, "empty", "add", product, 2, unavailable},
		{"set", "PATCH", itemPath, `{"quantity":3}`, revisionText, "set", product, 3, overflow},
		{"remove", "DELETE", itemPath, "", revisionText, "remove", product, 0, empty},
		{"clear", "DELETE", "/basket", "", "empty", "clear", uuid.Nil, 0, empty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &basketStub{view: tc.view}
			req := fixtureRequest(tc.method, tc.path, tc.body)
			if tc.header != "" {
				req.Header.Set(revisionHeader, tc.header)
			}
			w := serve(s, req)
			assertReply(t, w, 200, "")
			if len(s.calls) != 1 {
				t.Fatalf("calls = %v", s.calls)
			}
			got := s.calls[0]
			if got.method != tc.op || got.account != accountID || got.product != tc.product || got.quantity != tc.qty {
				t.Fatalf("incorrect call: %+v", got)
			}
			if tc.header == revisionText {
				if got.revision == nil || *got.revision != revision {
					t.Fatalf("expected revision %s, got %v", revision, got.revision)
				}
			} else if got.revision != nil {
				t.Fatalf("expected absent revision, got %v", got.revision)
			}
			var dto struct {
				Items         []map[string]json.RawMessage `json:"items"`
				Revision      json.RawMessage              `json:"revision"`
				TotalQuantity int                          `json:"total_quantity"`
				Subtotal      json.RawMessage              `json:"subtotal_price"`
				CanCheckout   bool                         `json:"can_checkout"`
				Blockers      []string                     `json:"checkout_blockers"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
				t.Fatal(err)
			}
			if dto.Items == nil || dto.Blockers == nil || dto.TotalQuantity != tc.view.TotalQuantity || dto.CanCheckout {
				t.Fatalf("invalid response: %s", w.Body)
			}
			if len(tc.view.Items) == 0 {
				if len(dto.Items) != 0 || string(dto.Revision) != "null" || string(dto.Subtotal) != "0" ||
					len(dto.Blockers) != 1 || dto.Blockers[0] != "empty_basket" {
					t.Fatalf("invalid empty response: %s", w.Body)
				}
				return
			}
			if len(dto.Items) != 1 || string(dto.Subtotal) != "null" || string(dto.Items[0]["total_price"]) != "null" ||
				string(dto.Revision) != fmt.Sprintf("%q", revisionText) || dto.Blockers[0] != string(tc.view.CheckoutBlockers[0]) {
				t.Fatalf("invalid item response: %s", w.Body)
			}
			if tc.name == "add" {
				for _, field := range []string{"title", "unit", "unit_price", "image_id"} {
					if string(dto.Items[0][field]) != "null" {
						t.Fatalf("unavailable field %s: %s", field, w.Body)
					}
				}
			}
			if tc.name == "set" && string(dto.Items[0]["unit_price"]) != "9007199254740991" {
				t.Fatalf("price was not serialized as a safe integer: %s", w.Body)
			}
		})
	}
}

func TestRejectInvalidRevision(t *testing.T) {
	for _, revisions := range [][]string{
		nil, {""}, {"bad"}, {"00000000-0000-0000-0000-000000000000"}, {strings.ToUpper(revisionText)},
		{"empty", "empty"}, {"empty," + revisionText}, {"null"}, {"*"}, {"urn:uuid:" + revisionText},
	} {
		t.Run(fmt.Sprint(revisions), func(t *testing.T) {
			s := &basketStub{}
			w := serve(s, fixtureRequest("POST", itemsPath, addJSON, revisions...))
			assertReply(t, w, 400, "invalid_request")
			if len(s.calls) != 0 {
				t.Fatal("invalid revision reached the use case")
			}
		})
	}
}

func TestRejectInvalidRequest(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body, code string
	}{
		{"bad path UUID", "PATCH", itemsPath + "/bad", `{"quantity":1}`, "invalid_product_id"},
		{"nil path UUID", "DELETE", itemsPath + "/00000000-0000-0000-0000-000000000000", "", "invalid_product_id"},
		{"bad body UUID", "POST", itemsPath, `{"product_id":"bad","quantity":2}`, "invalid_product_id"},
		{"missing product", "POST", itemsPath, `{"quantity":2}`, "invalid_request"},
		{"missing quantity", "PATCH", itemPath, `{}`, "invalid_request"},
		{"null product", "POST", itemsPath, `{"product_id":null,"quantity":2}`, "invalid_request"},
		{"null quantity", "PATCH", itemPath, `{"quantity":null}`, "invalid_request"},
		{"zero", "PATCH", itemPath, `{"quantity":0}`, "invalid_quantity"},
		{"negative", "PATCH", itemPath, `{"quantity":-1}`, "invalid_quantity"},
		{"too large", "PATCH", itemPath, `{"quantity":100}`, "invalid_quantity"},
		{"fraction", "PATCH", itemPath, `{"quantity":1.5}`, "invalid_quantity"},
		{"exponent", "PATCH", itemPath, `{"quantity":1e1}`, "invalid_quantity"},
		{"numeric string", "PATCH", itemPath, `{"quantity":"2"}`, "invalid_quantity"},
		{"unknown", "PATCH", itemPath, `{"quantity":1,"account_id":"ignored"}`, "invalid_request"},
		{"duplicate", "PATCH", itemPath, `{"quantity":1,"quantity":2}`, "invalid_request"},
		{"decoded duplicate", "PATCH", itemPath, `{"quantity":1,"quantit\u0079":2}`, "invalid_request"},
		{"wrong case", "PATCH", itemPath, `{"Quantity":1}`, "invalid_request"},
		{"malformed", "PATCH", itemPath, `{"quantity":1`, "invalid_request"},
		{"two documents", "PATCH", itemPath, `{"quantity":1}{}`, "invalid_request"},
		{"oversized", "PATCH", itemPath, `{"quantity":1}` + strings.Repeat(" ", 1024), "invalid_request"},
		{"remove body", "DELETE", itemPath, `{}`, "invalid_request"},
		{"clear body", "DELETE", "/basket", " ", "invalid_request"},
		{"get body", "GET", "/basket", " ", "invalid_request"},
		{"query", "GET", "/basket?account_id=x", "", "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &basketStub{}
			w := serve(s, fixtureRequest(tc.method, tc.path, tc.body, "empty"))
			assertReply(t, w, 400, tc.code)
			if len(s.calls) != 0 {
				t.Fatal("invalid request reached the use case")
			}
		})
	}
	t.Run("unsupported media type", func(t *testing.T) {
		s := &basketStub{}
		r := fixtureRequest("POST", itemsPath, addJSON, "empty")
		r.Header.Set("Content-Type", "text/plain")
		assertReply(t, serve(s, r), 415, "unsupported_media_type")
		if len(s.calls) != 0 {
			t.Fatal("unsupported media type reached the use case")
		}
	})
	t.Run("inclusive body limit", func(t *testing.T) {
		s := &basketStub{}
		body := addJSON + strings.Repeat(" ", 1024-len(addJSON))
		assertReply(t, serve(s, fixtureRequest("POST", itemsPath, body, "empty")), 200, "")
	})
}

func TestBasketErrorMapping(t *testing.T) {
	const secret = "private SQL and Redis details"
	for _, tc := range []struct {
		cause  error
		status int
		code   string
	}{
		{domain.ErrInvalidArguments, 400, "invalid_request"},
		{domain.ErrInvalidProductID, 400, "invalid_product_id"},
		{domain.ErrInvalidQuantity, 400, "invalid_quantity"},
		{domain.ErrItemNotFound, 404, "basket_item_not_found"},
		{domain.ErrRevisionConflict, 409, "basket_revision_conflict"},
		{domain.ErrQuantityLimit, 409, "basket_quantity_limit_exceeded"},
		{domain.ErrProductLimit, 409, "basket_product_limit_exceeded"},
		{usecase.ErrProductUnavailable, 409, "product_unavailable"},
		{domain.ErrCorruptedBasket, 500, "basket_corrupted"},
		{usecase.ErrInvalidProjection, 500, "internal_error"},
		{errors.New("unexpected failure"), 500, "internal_error"},
		{domain.ErrRedisUnavailable, 503, "basket_redis_unavailable"},
		{usecase.ErrCatalogUnavailable, 503, "basket_catalog_unavailable"},
		{context.DeadlineExceeded, 503, "service_unavailable"},
		{errors.Join(domain.ErrMutationUnknown, domain.ErrRedisUnavailable, context.DeadlineExceeded), 503, "basket_mutation_outcome_unknown"},
		{&usecase.CommittedError{Err: errors.Join(usecase.ErrCatalogUnavailable, context.DeadlineExceeded)}, 503, "basket_mutation_committed_view_unavailable"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			s := &basketStub{err: fmt.Errorf("%s: %w", secret, tc.cause)}
			w := serve(s, fixtureRequest("POST", itemsPath, addJSON, "empty"))
			assertReply(t, w, tc.status, tc.code)
			if len(s.calls) != 1 || strings.Contains(w.Body.String(), secret) {
				t.Fatalf("request retried or details leaked: calls=%v response=%s", s.calls, w.Body)
			}
		})
	}
}

func TestBasketFailureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		err              error
		status           int
		code, dependency string
	}{
		{domain.ErrCorruptedBasket, 500, "basket_corrupted", "redis"},
		{domain.ErrMutationUnknown, 503, "basket_mutation_outcome_unknown", "redis"},
		{&usecase.CommittedError{Err: usecase.ErrCatalogUnavailable}, 503, "basket_mutation_committed_view_unavailable", "catalog"},
		{domain.ErrRedisUnavailable, 503, "basket_redis_unavailable", "redis"},
		{usecase.ErrCatalogUnavailable, 503, "basket_catalog_unavailable", "catalog"},
		{errors.New("internal"), 500, "internal_error", "application"},
		{domain.ErrRevisionConflict, 409, "basket_revision_conflict", ""},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var logs bytes.Buffer
			stub := &basketStub{err: fmt.Errorf("secret-redis-key: %w", tc.err)}
			h := NewHandler(stub, slog.New(slog.NewJSONHandler(&logs, nil)))
			var requestID string
			router := chi.NewRouter()
			router.Use(chimiddleware.RequestID)
			router.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requestID = chimiddleware.GetReqID(r.Context())
					next.ServeHTTP(w, r)
				})
			})
			h.RegisterMutationRoutes(router)
			for _, id := range []string{"", "do-not-log-this-token"} {
				r := fixtureRequest("POST", itemsPath, addJSON, "empty")
				r.Header.Set(chimiddleware.RequestIDHeader, id)
				r.Header.Set("Cookie", "token=private")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				assertReply(t, w, tc.status, tc.code)
				if id == "" && tc.dependency != "" {
					var event map[string]any
					if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
						t.Fatal(err)
					}
					if requestID == "" || event["request_id"] != requestID || event["outcome"] != tc.code ||
						event["dependency"] != tc.dependency || event["module"] != "basket" || event["operation"] != "add" {
						t.Fatalf("unexpected log event: %v", event)
					}
				}
			}
			want := 1
			if tc.dependency == "" {
				want = 0
			}
			if strings.Count(logs.String(), "\n") != want || strings.Contains(logs.String(), "secret-redis-key") ||
				strings.Contains(logs.String(), "do-not-log-this-token") || strings.Contains(logs.String(), "private") ||
				strings.Contains(logs.String(), productText) {
				t.Fatalf("unexpected diagnostics: %s", logs.String())
			}
		})
	}
}
