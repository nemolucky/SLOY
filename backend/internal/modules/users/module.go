package users

import (
	"database/sql"
	"github.com/go-chi/chi/v5"

	"github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
)

func Register(r chi.Router, db *sql.DB) {
	repo := &repository.Store{DB: db}
	httpapi.Register(r, usecase.New(repo))
}
