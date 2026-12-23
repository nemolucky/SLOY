package httpapi_test

import (
	"context"
	"github.com/go-chi/chi/v5"
	model "github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/notifications/transport/http"
	logic "github.com/nemolucky/SLOY/backend/internal/modules/notifications/usecase"
	"net/http/httptest"
	"strings"
	"testing"
)

type fake struct{}

func (fake) List(context.Context) ([]model.Item, error) { return []model.Item{}, nil }
func (fake) Create(_ context.Context, n model.Item) (model.Item, error) {
	return model.Item{ID: 1, Name: n.Name}, nil
}
func TestCreate(t *testing.T) {
	r := chi.NewRouter()
	httpapi.Register(r, logic.New(fake{}))
	for body, status := range map[string]int{`{"name":"cake"}`: 201, `{"name":" "}`: 400, `{}{}`: 400, `{"id":7}`: 400} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != status {
			t.Errorf("%s got %d", body, w.Code)
		}
	}
}
