package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouterProbes(t *testing.T) {
	for _, available := range []bool{false, true} {
		calls := 0
		router := testRouter(t, &routeFixture{}, &routeFixture{}, func(ctx context.Context) error {
			calls++
			if _, ok := ctx.Deadline(); !ok {
				t.Error("readiness check needs a deadline")
			}
			if !available {
				return errors.New("private connection details")
			}
			return nil
		})
		live := httptest.NewRecorder()
		router.ServeHTTP(live, httptest.NewRequest(http.MethodGet, "/health/live", nil))
		if live.Code != http.StatusOK || calls != 0 {
			t.Fatal("liveness must not check dependencies")
		}
		ready := httptest.NewRecorder()
		router.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
		want := http.StatusServiceUnavailable
		if available {
			want = http.StatusOK
		}
		if ready.Code != want || calls != 1 {
			t.Fatalf("readiness: got %d, want %d, calls=%d", ready.Code, want, calls)
		}
		if !available && ready.Body.String() != "dependency unavailable\n" {
			t.Fatal("readiness exposed internal error")
		}
	}
}
