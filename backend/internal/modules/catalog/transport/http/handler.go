package http

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type Handler struct {
	catalog  UseCase
	uploader ImageUploader
	maxFile  int64
	uploads  chan struct{}
	log      *slog.Logger
}

func NewHandler(catalog UseCase, uploader ImageUploader, maxFile int64, concurrent int, log *slog.Logger) *Handler {
	return &Handler{catalog: catalog, uploader: uploader, maxFile: maxFile, uploads: make(chan struct{}, concurrent), log: log}
}

func (h *Handler) RegisterPublicRoutes(r chi.Router) {
	r.Get("/categories", h.publicCategories)
	r.Get("/products", h.publicProducts)
	r.Get("/products/{id}", h.publicProduct)
}
func (h *Handler) RegisterAdminReadRoutes(r chi.Router) {
	r.Get("/categories", h.adminCategories)
	r.Get("/products", h.adminProducts)
	r.Get("/products/{id}", h.adminProduct)
	r.Get("/images", h.listImages)
}
func (h *Handler) RegisterAdminWriteRoutes(r chi.Router) {
	r.Post("/categories", h.createCategory)
	r.Patch("/categories/{id}", h.updateCategory)
	r.Post("/products", h.createProduct)
	r.Patch("/products/{id}", h.updateProduct)
	r.Post("/images", h.uploadImage)
	r.Delete("/images/{id}", h.deleteImage)
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if _, err := query(r, ""); err != nil {
		writeError(w, err)
		return uuid.Nil, false
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return uuid.Nil, false
	}
	return id, true
}

func send(w http.ResponseWriter, status int, body any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	if status == http.StatusNoContent {
		httpresponse.NoContent(w)
		return
	}
	httpresponse.JSON(w, status, body)
}
