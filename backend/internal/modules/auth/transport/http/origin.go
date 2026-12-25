package httpapi

import (
	"mime"
	"net/http"
	"strings"

	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
	"github.com/nemolucky/SLOY/backend/pkg/httporigin"
)

func RequireOrigin(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowed[origin] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if safeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			origin, ok := requestOrigin(r)
			if _, trusted := allowed[origin]; !ok || !trusted {
				httpresponse.Error(w, http.StatusForbidden, "origin_not_allowed", "Origin not allowed")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func RequireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Content-Type")
		if len(values) == 1 {
			mediaType, _, err := mime.ParseMediaType(values[0])
			if err == nil && mediaType == "application/json" {
				next.ServeHTTP(w, r)
				return
			}
		}
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Expected application/json")
	})
}

func requestOrigin(r *http.Request) (string, bool) {
	origins := r.Header.Values("Origin")
	if len(origins) != 0 {
		if len(origins) != 1 || strings.Contains(origins[0], ",") {
			return "", false
		}
		return httporigin.Parse(origins[0], false)
	}
	referers := r.Header.Values("Referer")
	if len(referers) != 1 {
		return "", false
	}
	return httporigin.Parse(referers[0], true)
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
