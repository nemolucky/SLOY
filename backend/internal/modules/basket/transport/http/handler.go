package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type UseCase interface {
	Get(context.Context, uuid.UUID) (usecase.View, error)
	Add(context.Context, uuid.UUID, *uuid.UUID, uuid.UUID, int) (usecase.View, error)
	SetQuantity(context.Context, uuid.UUID, *uuid.UUID, uuid.UUID, int) (usecase.View, error)
	Remove(context.Context, uuid.UUID, *uuid.UUID, uuid.UUID) (usecase.View, error)
	Clear(context.Context, uuid.UUID, *uuid.UUID) (usecase.View, error)
}

type Handler struct {
	service UseCase
	log     *slog.Logger
	nextLog atomic.Int64
}

func NewHandler(service UseCase, log *slog.Logger) *Handler {
	return &Handler{service: service, log: log}
}

func (h *Handler) RegisterReadRoutes(r chi.Router) {
	r.Get("/basket", h.get)
}

func (h *Handler) RegisterMutationRoutes(r chi.Router) {
	r.Post("/basket/items", h.add)
	r.Patch("/basket/items/{product_id}", h.setQuantity)
	r.Delete("/basket/items/{product_id}", h.remove)
	r.Delete("/basket", h.clear)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	accountID, ok := requestAccount(w, r)
	if !ok {
		return
	}
	if err := requireNoBody(r); err != nil {
		writeError(w, err)
		return
	}
	view, err := h.service.Get(r.Context(), accountID)
	h.writeView(w, r, "get", view, err)
}

func (h *Handler) add(w http.ResponseWriter, r *http.Request) {
	accountID, ok := requestAccount(w, r)
	if !ok {
		return
	}
	revision, err := expectedRevision(r)
	if err != nil {
		writeError(w, err)
		return
	}
	input, err := readItem(w, r, true)
	if err != nil {
		writeError(w, err)
		return
	}
	view, err := h.service.Add(r.Context(), accountID, revision, input.productID, input.quantity)
	h.writeView(w, r, "add", view, err)
}

func (h *Handler) setQuantity(w http.ResponseWriter, r *http.Request) {
	accountID, ok := requestAccount(w, r)
	if !ok {
		return
	}
	id, ok := canonicalUUID(chi.URLParam(r, "product_id"))
	if !ok {
		writeError(w, domain.ErrInvalidProductID)
		return
	}
	revision, err := expectedRevision(r)
	if err != nil {
		writeError(w, err)
		return
	}
	input, err := readItem(w, r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	view, err := h.service.SetQuantity(r.Context(), accountID, revision, id, input.quantity)
	h.writeView(w, r, "set_quantity", view, err)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	accountID, ok := requestAccount(w, r)
	if !ok {
		return
	}
	id, ok := canonicalUUID(chi.URLParam(r, "product_id"))
	if !ok {
		writeError(w, domain.ErrInvalidProductID)
		return
	}
	revision, err := expectedRevision(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := requireNoBody(r); err != nil {
		writeError(w, err)
		return
	}
	view, err := h.service.Remove(r.Context(), accountID, revision, id)
	h.writeView(w, r, "remove", view, err)
}

func (h *Handler) clear(w http.ResponseWriter, r *http.Request) {
	accountID, ok := requestAccount(w, r)
	if !ok {
		return
	}
	revision, err := expectedRevision(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := requireNoBody(r); err != nil {
		writeError(w, err)
		return
	}
	view, err := h.service.Clear(r.Context(), accountID, revision)
	h.writeView(w, r, "clear", view, err)
}

func requestAccount(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok || principal.AccountID == uuid.Nil {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return uuid.Nil, false
	}
	if r.URL.RawQuery != "" {
		writeError(w, errRequest)
		return uuid.Nil, false
	}
	return principal.AccountID, true
}
