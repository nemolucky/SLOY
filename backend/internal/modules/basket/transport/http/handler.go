package httpapi

import (
	"context"
	"net/http"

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
}

func NewHandler(service UseCase) *Handler { return &Handler{service: service} }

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
	writeView(w, view, err)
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
	writeView(w, view, err)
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
	writeView(w, view, err)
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
	writeView(w, view, err)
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
	writeView(w, view, err)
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
