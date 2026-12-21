package app

import (
	"github.com/go-chi/chi/v5"
	mod "github.com/nemolucky/SLOY/backend/internal/modules/notifications"
)

func init() {
	features = append(features, feature{path: "/api/v1/notifications", mount: func(r chi.Router, d Dependencies) {
		mod.Register(r, d.DB)
	}})
}
