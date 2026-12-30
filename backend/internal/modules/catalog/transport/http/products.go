package http

import (
	"github.com/google/uuid"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
)

func (h *Handler) publicProducts(w http.ResponseWriter, r *http.Request) {
	filter, err := productQuery(r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := h.catalog.ListPublicProducts(r.Context(), filter)
	items := make([]productCard, 0, len(result.Items))
	for _, p := range result.Items {
		items = append(items, productCard{productFieldsOf(p.Product), p.ImageID})
	}
	send(w, 200, page[productCard]{items, pagination{result.Offset, result.Limit, result.HasMore}}, err)
}
func (h *Handler) adminProducts(w http.ResponseWriter, r *http.Request) {
	filter, err := productQuery(r, true)
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := h.catalog.ListAdminProducts(r.Context(), filter)
	items := make([]adminProductCard, 0, len(result.Items))
	for _, p := range result.Items {
		items = append(items, adminProductCard{productCard{productFieldsOf(p.Product), p.ImageID}, state(p.Product, p.Visible), adminMemberships(p.Categories)})
	}
	send(w, 200, page[adminProductCard]{items, pagination{result.Offset, result.Limit, result.HasMore}}, err)
}
func (h *Handler) publicProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.catalog.GetPublicProduct(r.Context(), id)
	send(w, 200, publicProductDetail{detail(p), publicMemberships(p.Categories)}, err)
}
func (h *Handler) adminProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.catalog.GetAdminProduct(r.Context(), id)
	send(w, 200, adminProductDetail{detail(p), state(p.Product, p.Visible), adminMemberships(p.Categories)}, err)
}
func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var in productRequest
	if err := readJSON(w, r, &in, productFields); err != nil {
		writeError(w, err)
		return
	}
	if in.Title.Value == nil || in.Price.Value == nil || in.Unit.Value == nil ||
		in.Categories.Present && in.Categories.Value == nil || in.Images.Present && in.Images.Value == nil {
		writeError(w, errRequest)
		return
	}
	cmd := usecase.CreateProductInput{Title: *in.Title.Value, Description: in.Description.Value, Price: *in.Price.Value, Unit: *in.Unit.Value, WeightGrams: in.Weight.Value}
	if in.Categories.Value != nil {
		cmd.CategoryIDs = *in.Categories.Value
	}
	if in.Images.Value != nil {
		cmd.ImageIDs = *in.Images.Value
	}
	if in.Nutrition.Value != nil {
		n := in.Nutrition.Value.command()
		cmd.Nutrition = &domain.Nutrition{Calories: n.Calories.Value, Protein: n.Protein.Value, Fat: n.Fat.Value, Carbohydrates: n.Carbohydrates.Value}
	}
	p, err := h.catalog.CreateProduct(r.Context(), cmd)
	if err == nil {
		w.Header().Set("Location", "/api/v1/admin/catalog/products/"+p.ID.String())
	}
	send(w, 201, adminProductDetail{detail(p), state(p.Product, p.Visible), adminMemberships(p.Categories)}, err)
}
func (h *Handler) updateProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in productRequest
	if err := readJSON(w, r, &in, productFields+" is_active"); err != nil {
		writeError(w, err)
		return
	}
	cmd := usecase.UpdateProductInput{Title: in.Title.Field, Description: in.Description.Field, Price: in.Price.Field, Unit: in.Unit.Field,
		WeightGrams: in.Weight.Field, CategoryIDs: usecase.Field[[]uuid.UUID]{Present: in.Categories.Present, Value: (*[]uuid.UUID)(in.Categories.Value)}, ImageIDs: usecase.Field[[]uuid.UUID]{Present: in.Images.Present, Value: (*[]uuid.UUID)(in.Images.Value)}, IsActive: in.Active.Field}
	cmd.Nutrition.Present = in.Nutrition.Present
	if in.Nutrition.Value != nil {
		n := in.Nutrition.Value.command()
		cmd.Nutrition.Value = &n
	}
	p, err := h.catalog.UpdateProduct(r.Context(), id, cmd)
	send(w, 200, adminProductDetail{detail(p), state(p.Product, p.Visible), adminMemberships(p.Categories)}, err)
}
