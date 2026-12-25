package httpresponse

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{Code: code, Message: message})
}

func NoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func RateLimited(w http.ResponseWriter, retryAfter time.Duration, code string) {
	seconds := retryAfter / time.Second
	if retryAfter%time.Second > 0 {
		seconds++
	}
	w.Header().Set("Retry-After", strconv.FormatInt(int64(max(1, seconds)), 10))
	Error(w, http.StatusTooManyRequests, code, "Too many requests")
}
