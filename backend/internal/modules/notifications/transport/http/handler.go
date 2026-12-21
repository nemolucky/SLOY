package httpapi

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	logic "github.com/nemolucky/SLOY/backend/internal/modules/notifications/usecase"
	"io"
	"net/http"
)

func Register(r chi.Router, s logic.UseCase) {
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.List(r.Context())
		if err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		out := make([]Response, 0, len(items))
		for _, item := range items {
			out = append(out, response(item))
		}
		respond(w, http.StatusOK, out)
	})
	r.Post("/", func(w http.ResponseWriter, r *http.Request) {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		var in CreateRequest
		if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		v, err := s.Create(r.Context(), in.Name)
		if errors.Is(err, logic.ErrName) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		respond(w, http.StatusCreated, response(v))
	})
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
