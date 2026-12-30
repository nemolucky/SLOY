package http

import (
	"github.com/google/uuid"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
)

func (h *Handler) publicCategories(w http.ResponseWriter, r *http.Request) {
	if _, err := query(r, ""); err != nil {
		writeError(w, err)
		return
	}
	nodes, err := h.catalog.ListPublicCategories(r.Context())
	send(w, 200, publicTree(nodes), err)
}
func (h *Handler) adminCategories(w http.ResponseWriter, r *http.Request) {
	if _, err := query(r, ""); err != nil {
		writeError(w, err)
		return
	}
	nodes, err := h.catalog.ListAdminCategories(r.Context())
	send(w, 200, adminTree(nodes), err)
}
func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryRequest
	if err := readJSON(w, r, &in, "title parent_id"); err != nil {
		writeError(w, err)
		return
	}
	if in.Title.Value == nil {
		writeError(w, errRequest)
		return
	}
	node, err := h.catalog.CreateCategory(r.Context(), usecase.CreateCategoryInput{Title: *in.Title.Value, ParentID: (*uuid.UUID)(in.Parent.Value)})
	if err != nil {
		writeError(w, err)
		return
	}
	send(w, 201, adminCategory(node), nil)
}
func (h *Handler) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in categoryRequest
	if err := readJSON(w, r, &in, "title parent_id is_active"); err != nil {
		writeError(w, err)
		return
	}
	node, err := h.catalog.UpdateCategory(r.Context(), id, usecase.UpdateCategoryInput{Title: in.Title.Field, ParentID: usecase.Field[uuid.UUID]{Present: in.Parent.Present, Value: (*uuid.UUID)(in.Parent.Value)}, IsActive: in.Active.Field})
	if err != nil {
		writeError(w, err)
		return
	}
	send(w, 200, adminCategory(node), nil)
}
