package health

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	r := chi.NewRouter()
	Register(r, func(context.Context) error { return context.Canceled })
	for path, want := range map[string]int{"/health/live": 200, "/health/ready": 503} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}
