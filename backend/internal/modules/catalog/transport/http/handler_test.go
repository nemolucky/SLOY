package http

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

type catalogFixture struct {
	UseCase
	id    uuid.UUID
	patch usecase.UpdateProductInput
}

func (f *catalogFixture) ListPublicCategories(context.Context) ([]*usecase.CategoryNode, error) {
	return nil, nil
}
func (f *catalogFixture) ListAdminCategories(context.Context) ([]*usecase.CategoryNode, error) {
	return nil, nil
}
func (f *catalogFixture) CreateCategory(context.Context, usecase.CreateCategoryInput) (*usecase.CategoryNode, error) {
	return &usecase.CategoryNode{}, nil
}
func (f *catalogFixture) UpdateCategory(context.Context, uuid.UUID, usecase.UpdateCategoryInput) (*usecase.CategoryNode, error) {
	return &usecase.CategoryNode{}, nil
}
func (f *catalogFixture) ListPublicProducts(context.Context, usecase.ProductListFilter) (usecase.ProductPage, error) {
	return usecase.ProductPage{Limit: 20}, nil
}
func (f *catalogFixture) ListAdminProducts(ctx context.Context, in usecase.ProductListFilter) (usecase.ProductPage, error) {
	return f.ListPublicProducts(ctx, in)
}
func (f *catalogFixture) GetPublicProduct(_ context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	if id != f.id {
		return domain.ProductDetails{}, domain.ErrProductNotFound
	}
	return domain.ProductDetails{Product: domain.Product{ID: id}}, nil
}
func (f *catalogFixture) GetAdminProduct(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	return f.GetPublicProduct(ctx, id)
}
func (f *catalogFixture) CreateProduct(_ context.Context, in usecase.CreateProductInput) (domain.ProductDetails, error) {
	return domain.ProductDetails{Nutrition: in.Nutrition}, nil
}
func (f *catalogFixture) UpdateProduct(_ context.Context, _ uuid.UUID, in usecase.UpdateProductInput) (domain.ProductDetails, error) {
	f.patch = in
	return domain.ProductDetails{}, nil
}
func (f *catalogFixture) ListAdminImages(context.Context, bool, int, *int) (usecase.ImagePage, error) {
	return usecase.ImagePage{Limit: 20}, nil
}
func (f *catalogFixture) DeleteAdminImage(_ context.Context, id uuid.UUID) error {
	if id == f.id {
		return nil
	}
	return images.ErrImageReferenced
}

func catalogRouter(h *Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Route("/catalog", h.RegisterPublicRoutes)
	r.Route("/admin/catalog", func(r chi.Router) { h.RegisterAdminReadRoutes(r); h.RegisterAdminWriteRoutes(r) })
	return r
}

func TestCatalogRoutesAndDTO(t *testing.T) {
	f := &catalogFixture{id: uuid.New()}
	r := catalogRouter(NewHandler(f, nil, 1024, 1, slog.Default()))
	id := f.id.String()
	for _, tc := range []struct {
		method, path, body, includes, excludes string
		status                                 int
	}{
		{"GET", "/catalog/categories", "", "[]", "is_active", 200},
		{"GET", "/catalog/products", "", "\"items\":[]", "is_visible", 200},
		{"GET", "/catalog/products/" + id, "", "\"images\":[]", "is_active", 200},
		{"GET", "/catalog/products/not-a-uuid", "", "invalid_request", "", 400},
		{"GET", "/catalog/products?limit=2&limit=3", "", "invalid_request", "", 400},
		{"GET", "/catalog/products?is_active=true", "", "invalid_request", "", 400},
		{"GET", "/catalog/products?offset=999999999999999999999", "", "invalid_request", "", 400},
		{"GET", "/admin/catalog/categories", "", "[]", "", 200},
		{"POST", "/admin/catalog/categories", `{"title":"Cake","parent_id":null}`, `"parent_id":null`, "", 201},
		{"PATCH", "/admin/catalog/categories/" + id, `{"is_active":false}`, `"children":[]`, "", 200},
		{"GET", "/admin/catalog/products?is_active=false", "", "\"items\":[]", "", 200},
		{"GET", "/admin/catalog/products/" + id, "", "\"is_active\":false", "", 200},
		{"POST", "/admin/catalog/products", `{"title":"Cake","price":1,"unit":"piece","nutrition":{"calories":"320.50"}}`, `"calories":"320.50"`, "", 201},
		{"POST", "/admin/catalog/products", `{"title":"Cake","price":1.0,"unit":"piece"}`, "invalid_request", "", 400},
		{"POST", "/admin/catalog/products", `{"title":"Cake","price":1,"unit":"piece","category_ids":null}`, "invalid_request", "", 400},
		{"PATCH", "/admin/catalog/products/" + id, `{"description":null,"is_active":false,"image_ids":[],"nutrition":{"fat":null,"protein":"0.01"}}`, `"nutrition":null`, "", 200},
		{"GET", "/admin/catalog/images?unused_only=true", "", "\"items\":[]", "", 200},
		{"GET", "/admin/catalog/images?unused_only=1", "", "invalid_request", "", 400},
		{"DELETE", "/admin/catalog/images/" + id, "", "", "", 204},
		{"DELETE", "/admin/catalog/images/" + uuid.NewString(), "", "image_referenced", "", 409},
	} {
		t.Run(tc.method+" "+tc.path+tc.body, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.includes) || tc.excludes != "" && strings.Contains(w.Body.String(), tc.excludes) {
				t.Fatalf("HTTP %d %s", w.Code, w.Body.String())
			}
			if tc.status == 204 && w.Body.Len() != 0 {
				t.Fatal("204 included a body")
			}
		})
	}
	p := f.patch
	if !p.Description.Present || p.Description.Value != nil || !p.IsActive.Present || *p.IsActive.Value ||
		p.ImageIDs.Value == nil || len(*p.ImageIDs.Value) != 0 || p.CategoryIDs.Present || p.Nutrition.Value == nil ||
		!p.Nutrition.Value.Fat.Present || p.Nutrition.Value.Fat.Value != nil || *p.Nutrition.Value.Protein.Value != 1 {
		t.Fatalf("PATCH presence lost: %+v", p)
	}
}

func TestStrictJSONAndBudget(t *testing.T) {
	for _, raw := range []string{"", `null`, `[]`, `{"Title":"X"}`, `{"title":"X","titl\u0065":"Y"}`, `{"title":"X"} {}`, `{"title":"` + string([]byte{0xff}) + `"}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if err := readJSON(httptest.NewRecorder(), r, &categoryRequest{}, "title parent_id"); !errors.Is(err, errRequest) {
			t.Fatalf("%q: %v", raw, err)
		}
	}
	var in productRequest
	maxDescription := strings.Repeat(`\ud83d\ude00`, 5000)
	title := strings.Repeat(`\ud83d\ude00`, 200)
	ids := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = `"` + uuid.NewString() + `"`
		}
		return strings.Join(out, ",")
	}
	body := `{"description":"` + maxDescription + `","title":"` + title + `","price":9007199254740991,"unit":"piece","weight_grams":2147483647,"is_active":true,"category_ids":[` + ids(20) + `],"image_ids":[` + ids(5) + `],"nutrition":{"calories":"99999.99","protein":"100.00","fat":"100.00","carbohydrates":"100.00"}}`
	r := httptest.NewRequest("PATCH", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if err := readJSON(httptest.NewRecorder(), r, &in, productFields+" is_active"); err != nil {
		t.Fatalf("maximal escaped payload (%d bytes): %v", len(body), err)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat(" ", jsonLimit+1)))
	r.Header.Set("Content-Type", "application/json")
	var oversized *http.MaxBytesError
	if err := readJSON(httptest.NewRecorder(), r, &in, productFields); !errors.As(err, &oversized) {
		t.Fatalf("oversized: %v", err)
	}
	for _, bad := range []string{`"-1"`, `"1.000"`, `"9999999999"`, `1.0`, `"1e2"`, `" 1"`, `"1."`} {
		if err := new(hundredths).UnmarshalJSON([]byte(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

type imageUploaderFn func(context.Context, uuid.UUID, images.Visibility, io.Reader) (*images.Image, error)

func (f imageUploaderFn) Upload(ctx context.Context, id uuid.UUID, v images.Visibility, r io.Reader) (*images.Image, error) {
	return f(ctx, id, v, r)
}

func TestMultipartValidationAndAdmission(t *testing.T) {
	account := uuid.New()
	calls := 0
	var stage string
	h := NewHandler(nil, imageUploaderFn(func(_ context.Context, id uuid.UUID, v images.Visibility, r io.Reader) (*images.Image, error) {
		calls++
		file := r.(*os.File)
		stage = file.Name()
		if id != account || v != images.VisibilityPublic {
			t.Fatal("wrong uploader or visibility")
		}
		data, err := io.ReadAll(r)
		if err != nil || string(data) != "image" {
			t.Fatalf("staged data: %q, %v", data, err)
		}
		mime, n := "image/png", int64(len(data))
		return &images.Image{ID: uuid.New(), UploadedBy: id, ObjectKey: "secret", Visibility: v, Status: images.StatusReady,
			UploadCompleted: true, ContentType: &mime, SizeBytes: &n, CreatedAt: time.Now()}, nil
	}), 8, 1, slog.Default())
	request := func(data, extra string) (*http.Request, *bytes.Buffer) {
		t.Helper()
		var b bytes.Buffer
		form := multipart.NewWriter(&b)
		if data != "missing" {
			file, err := form.CreateFormFile("file", "unsanitized.svg")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(file, data); err != nil {
				t.Fatal(err)
			}
		}
		if extra != "" {
			if err := form.WriteField(extra, "bad"); err != nil {
				t.Fatal(err)
			}
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/admin/catalog/images", bytes.NewReader(b.Bytes()))
		req.Header.Set("Content-Type", form.FormDataContentType())
		req = req.WithContext(middleware.WithPrincipal(req.Context(), auth.Principal{AccountID: account}))
		return req, &b
	}
	for _, tc := range []struct {
		data, extra string
		want        int
	}{
		{"missing", "", 400}, {"", "", 400}, {"image", "file", 400}, {"image", "visibility", 400}, {"image", "uploaded_by", 400},
		{"123456789", "", 413}, {"image", "", 201},
	} {
		req, _ := request(tc.data, tc.extra)
		w := httptest.NewRecorder()
		h.uploadImage(w, req)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%+v got %d %s", tc, w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("uploader called %d times", calls)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file retained: %v", err)
	}
	req, b := request("image", "")
	req.ContentLength = -1
	req.Body = io.NopCloser(io.MultiReader(b, strings.NewReader(strings.Repeat(" ", multipartOverhead+100))))
	w := httptest.NewRecorder()
	h.uploadImage(w, req)
	if w.Code != 413 || calls != 1 {
		t.Fatalf("oversized chunked body: %d", w.Code)
	}
	req, b = request("image", "")
	req.Body = io.NopCloser(bytes.NewReader(b.Bytes()[:b.Len()-8]))
	w = httptest.NewRecorder()
	h.uploadImage(w, req)
	if w.Code != 400 || calls != 1 {
		t.Fatalf("malformed boundary: %d", w.Code)
	}
	req, _ = request("image", "")
	req.Header.Set("Content-Type", "multipart/form-data")
	w = httptest.NewRecorder()
	h.uploadImage(w, req)
	if w.Code != 400 {
		t.Fatalf("missing boundary: %d", w.Code)
	}
	req, _ = request("image", "")
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	h.uploadImage(httptest.NewRecorder(), req.WithContext(ctx))
	if calls != 1 {
		t.Fatal("canceled request called uploader")
	}
	req, _ = request("image", "")
	body := &readCounter{ReadCloser: req.Body}
	req.Body = body
	started, finish := make(chan struct{}), make(chan struct{})
	h.uploader = imageUploaderFn(func(_ context.Context, _ uuid.UUID, _ images.Visibility, _ io.Reader) (*images.Image, error) {
		close(started)
		<-finish
		return nil, storage.ErrStorageUnavailable
	})
	first, _ := request("image", "")
	firstResponse := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); h.uploadImage(firstResponse, first) }()
	select {
	case <-started:
	case <-done:
		t.Fatalf("first upload failed to enter uploader: %d", firstResponse.Code)
	case <-time.After(time.Second):
		close(finish)
		<-done
		t.Fatal("first upload failed to acquire admission slot")
	}
	w = httptest.NewRecorder()
	h.uploadImage(w, req)
	close(finish)
	<-done
	if w.Code != 429 || body.reads != 0 || firstResponse.Code != 503 || len(h.uploads) != 0 {
		t.Fatalf("admission: first=%d second=%d reads=%d slots=%d", firstResponse.Code, w.Code, body.reads, len(h.uploads))
	}

}

type readCounter struct {
	io.ReadCloser
	reads int
}

func (r *readCounter) Read(b []byte) (int, error) { r.reads++; return r.ReadCloser.Read(b) }

func TestCatalogErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{images.ErrImageNotFound, 404, "not_found"}, {images.ErrImageNotReady, 409, "image_not_ready"},
		{usecase.ErrCategoryCycle, 409, "category_cycle"}, {usecase.ErrCategoryDepthExceeded, 409, "category_depth_exceeded"},
		{usecase.ErrPublicationRequirements, 409, "publication_requirements_not_met"},
		{storage.ErrStorageUnavailable, 503, "service_unavailable"}, {errors.New("internal object_key"), 500, "internal_error"},
	} {
		w := httptest.NewRecorder()
		writeError(w, tc.err)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "object_key") {
			t.Fatalf("%v: %d %s", tc.err, w.Code, w.Body.String())
		}
	}
}
