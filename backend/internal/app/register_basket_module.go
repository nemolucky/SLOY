package app

import (
	"github.com/go-chi/chi/v5"
	mod "github.com/nemolucky/SLOY/backend/internal/modules/basket"
)

func init() {
	features = append(features, feature{path: "/api/v1/basket", mount: func(r chi.Router, d Dependencies) {
		mod.Register(r, d.DB)
	}})
}
