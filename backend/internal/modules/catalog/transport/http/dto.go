package http

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
)

const (
	productFields   = "title description price unit weight_grams nutrition category_ids image_ids"
	categoryFields  = "title parent_id"
	nutritionFields = "calories protein fat carbohydrates"
)

type productRequest struct {
	Title       field[string]           `json:"title"`
	Description field[string]           `json:"description"`
	Price       field[int64]            `json:"price"`
	Unit        field[domain.Unit]      `json:"unit"`
	Weight      field[int32]            `json:"weight_grams"`
	Nutrition   field[nutritionRequest] `json:"nutrition"`
	Categories  field[inputIDs]         `json:"category_ids"`
	Images      field[inputIDs]         `json:"image_ids"`
	Active      field[bool]             `json:"is_active"`
}

type hundredths int32

func (d *hundredths) UnmarshalJSON(b []byte) error {
	var s string
	if len(b) > 50 || json.Unmarshal(b, &s) != nil {
		return errRequest
	}
	whole, fraction, decimal := strings.Cut(s, ".")
	if len(whole) == 0 || len(whole) > 5 || decimal && (len(fraction) == 0 || len(fraction) > 2) {
		return errRequest
	}
	digits := whole + fraction
	if strings.IndexFunc(digits, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return errRequest
	}
	n, err := strconv.Atoi(digits + strings.Repeat("0", 2-len(fraction)))
	if err != nil {
		return errRequest
	}
	*d = hundredths(n)
	return nil
}

type nutritionRequest struct {
	Calories field[hundredths] `json:"calories"`
	Protein  field[hundredths] `json:"protein"`
	Fat      field[hundredths] `json:"fat"`
	Carbs    field[hundredths] `json:"carbohydrates"`
}

func (n *nutritionRequest) UnmarshalJSON(data []byte) error {
	type plain nutritionRequest
	var p plain
	if err := decodeObject(data, &p, nutritionFields); err != nil {
		return err
	}
	if !p.Calories.Present && !p.Protein.Present && !p.Fat.Present && !p.Carbs.Present {
		return errRequest
	}
	*n = nutritionRequest(p)
	return nil
}
func (n nutritionRequest) command() usecase.NutritionUpdate {
	return usecase.NutritionUpdate{
		Calories:      usecase.Field[int32]{Present: n.Calories.Present, Value: (*int32)(n.Calories.Value)},
		Protein:       usecase.Field[int32]{Present: n.Protein.Present, Value: (*int32)(n.Protein.Value)},
		Fat:           usecase.Field[int32]{Present: n.Fat.Present, Value: (*int32)(n.Fat.Value)},
		Carbohydrates: usecase.Field[int32]{Present: n.Carbs.Present, Value: (*int32)(n.Carbs.Value)},
	}
}

type categoryRequest struct {
	Title  field[string]  `json:"title"`
	Parent field[inputID] `json:"parent_id"`
	Active field[bool]    `json:"is_active"`
}
type categoryNode struct {
	ID       uuid.UUID      `json:"id"`
	Title    string         `json:"title"`
	Children []categoryNode `json:"children"`
}
type adminCategoryNode struct {
	ID              uuid.UUID           `json:"id"`
	Title           string              `json:"title"`
	ParentID        *uuid.UUID          `json:"parent_id"`
	IsActive        bool                `json:"is_active"`
	EffectiveActive bool                `json:"effective_active"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
	Children        []adminCategoryNode `json:"children"`
}

func publicTree(nodes []*usecase.CategoryNode) []categoryNode {
	out := make([]categoryNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, categoryNode{n.ID, n.Title, publicTree(n.Children)})
	}
	return out
}
func adminTree(nodes []*usecase.CategoryNode) []adminCategoryNode {
	out := make([]adminCategoryNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, adminCategory(n))
	}
	return out
}
func adminCategory(n *usecase.CategoryNode) adminCategoryNode {
	return adminCategoryNode{n.ID, n.Title, n.ParentID, n.IsActive, n.EffectiveActive, n.CreatedAt.UTC(), n.UpdatedAt.UTC(), adminTree(n.Children)}
}

type categoryRef struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}
type publicMembership struct {
	categoryRef
	Path []categoryRef `json:"path"`
}
type adminMembership struct {
	categoryRef
	ParentID        *uuid.UUID `json:"parent_id"`
	IsActive        bool       `json:"is_active"`
	EffectiveActive bool       `json:"effective_active"`
}

func publicMemberships(in []domain.Membership) []publicMembership {
	out := make([]publicMembership, 0, len(in))
	for _, c := range in {
		path := make([]categoryRef, 0, len(c.Path))
		for _, ref := range c.Path {
			path = append(path, categoryRef(ref))
		}
		out = append(out, publicMembership{categoryRef(c.CategoryRef), path})
	}
	return out
}
func adminMemberships(in []domain.Membership) []adminMembership {
	out := make([]adminMembership, 0, len(in))
	for _, c := range in {
		out = append(out, adminMembership{categoryRef(c.CategoryRef), c.ParentID, c.IsActive, c.EffectiveActive})
	}
	return out
}

type productFieldsDTO struct {
	ID          uuid.UUID   `json:"id"`
	Title       string      `json:"title"`
	Price       int64       `json:"price"`
	Unit        domain.Unit `json:"unit"`
	WeightGrams *int32      `json:"weight_grams"`
}

func productFieldsOf(p domain.Product) productFieldsDTO {
	return productFieldsDTO{p.ID, p.Title, p.Price, p.Unit, p.WeightGrams}
}

type productCard struct {
	productFieldsDTO
	ImageID *uuid.UUID `json:"image_id"`
}
type adminProductCard struct {
	productCard
	adminState
	Categories []adminMembership `json:"categories"`
}
type adminState struct {
	IsActive  bool      `json:"is_active"`
	IsVisible bool      `json:"is_visible"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func state(p domain.Product, visible bool) adminState {
	return adminState{p.IsActive, visible, p.CreatedAt.UTC(), p.UpdatedAt.UTC()}
}

type galleryImage struct {
	ID        uuid.UUID `json:"id"`
	SortOrder int32     `json:"sort_order"`
}
type nutritionDTO struct {
	Calories      *string `json:"calories"`
	Protein       *string `json:"protein"`
	Fat           *string `json:"fat"`
	Carbohydrates *string `json:"carbohydrates"`
}

func decimal(v *int32) *string {
	if v == nil {
		return nil
	}
	s := fmt.Sprintf("%d.%02d", *v/100, *v%100)
	return &s
}

type productDetail struct {
	productFieldsDTO
	Description *string        `json:"description"`
	Nutrition   *nutritionDTO  `json:"nutrition"`
	Images      []galleryImage `json:"images"`
}

func detail(p domain.ProductDetails) productDetail {
	images := make([]galleryImage, 0, len(p.Images))
	for _, i := range p.Images {
		images = append(images, galleryImage{i.ImageID, i.SortOrder})
	}
	var n *nutritionDTO
	if p.Nutrition != nil {
		v := p.Nutrition
		n = &nutritionDTO{decimal(v.Calories), decimal(v.Protein), decimal(v.Fat), decimal(v.Carbohydrates)}
	}
	return productDetail{productFieldsOf(p.Product), p.Description, n, images}
}

type publicProductDetail struct {
	productDetail
	Categories []publicMembership `json:"categories"`
}
type adminProductDetail struct {
	productDetail
	adminState
	Categories []adminMembership `json:"categories"`
}

type pagination struct {
	Offset  int  `json:"offset"`
	Limit   int  `json:"limit"`
	HasMore bool `json:"has_more"`
}
type page[T any] struct {
	Items      []T        `json:"items"`
	Pagination pagination `json:"pagination"`
}
type uploadedImage struct {
	ID          uuid.UUID `json:"id"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}
type adminImage struct {
	uploadedImage
	IsReferenced bool `json:"is_referenced"`
}
