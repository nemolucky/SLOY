package notifications

import (
	"database/sql"
	"github.com/go-chi/chi/v5"

	"github.com/nemolucky/SLOY/backend/internal/modules/notifications/repository"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/notifications/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/notifications/usecase"
)

func Register(r chi.Router, db *sql.DB) {
	repo := &repository.Store{DB: db}
	httpapi.Register(r, usecase.New(repo))
}
