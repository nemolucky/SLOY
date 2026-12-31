package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

const catalogAdminPath = "/admin/catalog"

type catalogHTTPFixture struct {
	e             *e2eAPI
	admin, public *http.Client
	session       e2eSession
	prefix        string
}

func newCatalogHTTPFixture(t *testing.T, e *e2eAPI) catalogHTTPFixture {
	t.Helper()
	admin := e.client(t, true)
	prefix := "matrix-" + uuid.NewString()
	id, code := e.challenge(t, admin, "/auth/register", prefix+"@example.test", "")
	session := e.verify(t, admin, id, code)
	_, err := e.pool.Exec(e.ctx, "UPDATE auth.accounts SET role='admin' WHERE id=$1", session.account.ID)
	mustE2E(t, err)
	return catalogHTTPFixture{e, admin, e.client(t, false), session, prefix}
}

func (f catalogHTTPFixture) change(t *testing.T, method, path string, body any) e2eResponse {
	t.Helper()
	return f.e.request(t, f.admin, method, catalogAdminPath+path, e2eRequest{body: body, origin: allowedOrigin, csrf: f.session.csrf})
}

func (f catalogHTTPFixture) readPublic(t *testing.T, path string) e2eResponse {
	t.Helper()
	return f.e.request(t, f.public, "GET", "/catalog"+path, e2eRequest{})
}

func catalogDecode[T any](t *testing.T, response e2eResponse, code int) T {
	t.Helper()
	expectHTTP(t, response, code, "")
	var result T
	mustE2E(t, json.Unmarshal(response.body, &result))
	return result
}

type catalogCategory struct {
	ID        uuid.UUID         `json:"id"`
	Parent    *uuid.UUID        `json:"parent_id"`
	Title     string            `json:"title"`
	Active    bool              `json:"is_active"`
	Effective bool              `json:"effective_active"`
	Children  []catalogCategory `json:"children"`
}

type catalogProduct struct {
	ID          uuid.UUID            `json:"id"`
	Title       string               `json:"title"`
	Description *string              `json:"description"`
	Weight      *int                 `json:"weight_grams"`
	Price       int64                `json:"price"`
	Unit        string               `json:"unit"`
	Active      bool                 `json:"is_active"`
	Visible     bool                 `json:"is_visible"`
	Updated     time.Time            `json:"updated_at"`
	Categories  []catalogCategory    `json:"categories"`
	Images      []catalogGalleryItem `json:"images"`
	Nutrition   map[string]*string   `json:"nutrition"`
}

type catalogGalleryItem struct {
	ID       uuid.UUID `json:"id"`
	Position int       `json:"sort_order"`
}

type catalogPage[T any] struct {
	Items      []T `json:"items"`
	Pagination struct {
		Offset int  `json:"offset"`
		Limit  int  `json:"limit"`
		More   bool `json:"has_more"`
	} `json:"pagination"`
}

func (f catalogHTTPFixture) newCategory(t *testing.T, title string, parent *uuid.UUID) catalogCategory {
	t.Helper()
	return catalogDecode[catalogCategory](t, f.change(t, "POST", "/categories", map[string]any{"title": title, "parent_id": parent}), 201)
}
func (f catalogHTTPFixture) product(t *testing.T, id uuid.UUID) catalogProduct {
	t.Helper()
	return catalogDecode[catalogProduct](t, f.change(t, "GET", "/products/"+id.String(), nil), 200)
}
func (f catalogHTTPFixture) patch(t *testing.T, id uuid.UUID, body any) catalogProduct {
	t.Helper()
	return catalogDecode[catalogProduct](t, f.change(t, "PATCH", "/products/"+id.String(), body), 200)
}

type catalogUploaded struct {
	ID          uuid.UUID `json:"id"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
}

func (f catalogHTTPFixture) multipart(t *testing.T, body io.Reader, contentType string) e2eResponse {
	t.Helper()
	r, err := http.NewRequestWithContext(f.e.ctx, "POST", f.e.server.URL+"/api/v1"+catalogAdminPath+"/images", body)
	mustE2E(t, err)
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Origin", allowedOrigin)
	r.Header.Set("X-CSRF-Token", f.session.csrf)
	res, err := f.admin.Do(r)
	mustE2E(t, err)
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	mustE2E(t, err)
	return e2eResponse{status: res.StatusCode, body: data, header: res.Header}
}
func catalogMultipart(t *testing.T, parts ...[]byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, data := range parts {
		w, err := mw.CreateFormFile("file", "../../untrusted.svg")
		mustE2E(t, err)
		_, err = w.Write(data)
		mustE2E(t, err)
	}
	mustE2E(t, mw.Close())
	return &body, mw.FormDataContentType()
}

func catalogPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	pixels.SetNRGBA(0, 0, color.NRGBA{R: 99, A: 80})
	mustE2E(t, png.Encode(&b, pixels))
	return b.Bytes()
}

func (f catalogHTTPFixture) upload(t *testing.T, data []byte) catalogUploaded {
	t.Helper()
	body, contentType := catalogMultipart(t, data)
	return catalogDecode[catalogUploaded](t, f.multipart(t, body, contentType), 201)
}

func testCatalogMatrix(t *testing.T, e *e2eAPI) {
	f := newCatalogHTTPFixture(t, e)
	t.Run("category hierarchy and atomic rejection", f.categoryMatrix)
	t.Run("authorization on every admin operation", f.authorizationMatrix)
	t.Run("product publication and full lifecycle", f.productLifecycle)
	t.Run("creation rollback and nutrition precision", f.productValidation)
	t.Run("search sort and pagination", f.listMatrix)
	t.Run("multipart and binary output", f.multipartMatrix)
	t.Run("concurrent HTTP mutations", f.concurrentHTTP)
	t.Run("admin image library", f.libraryMatrix)
	t.Run("in-flight mutation after session revocation", f.inFlightRevocation)
}

func (f catalogHTTPFixture) categoryMatrix(t *testing.T) {
	a := f.newCategory(t, f.prefix+" B", nil)
	b := f.newCategory(t, f.prefix+" A", nil)
	child := f.newCategory(t, f.prefix+" child", &a.ID)
	leaf := f.newCategory(t, f.prefix+" leaf", &child.ID)
	for _, tc := range []struct {
		name, code string
		parent     any
		title      string
		status     int
	}{
		{"fourth level", "category_depth_exceeded", leaf.ID, "Fourth", 409},
		{"missing parent", "not_found", uuid.New(), "Missing", 404},
		{"bad UUID", "invalid_request", "bad", "Bad", 400},
		{"blank title", "invalid_request", nil, " ", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectHTTP(t, f.change(t, "POST", "/categories", map[string]any{"title": tc.title, "parent_id": tc.parent}), tc.status, tc.code)
		})
	}
	for _, tc := range []struct {
		name, code string
		id, parent uuid.UUID
	}{
		{"self", "category_cycle", a.ID, a.ID},
		{"descendant", "category_cycle", a.ID, leaf.ID},
		{"deep subtree", "category_depth_exceeded", a.ID, b.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectHTTP(t, f.change(t, "PATCH", "/categories/"+tc.id.String(), map[string]any{"title": "leaked rename", "parent_id": tc.parent}), 409, tc.code)
		})
	}
	roots := catalogDecode[[]catalogCategory](t, f.change(t, "GET", "/categories", nil), 200)
	relevant := []catalogCategory{}
	for _, r := range roots {
		if strings.HasPrefix(r.Title, f.prefix) {
			relevant = append(relevant, r)
		}
	}
	if len(relevant) != 2 || relevant[0].ID != b.ID || relevant[1].ID != a.ID || len(relevant[1].Children) != 1 ||
		len(relevant[1].Children[0].Children) != 1 || relevant[1].Children[0].Children[0].ID != leaf.ID {
		t.Fatalf("unexpected roots or partially applied mutation: %+v", relevant)
	}
	for _, parent := range []*uuid.UUID{nil, &b.ID} {
		node := catalogDecode[catalogCategory](t, f.change(t, "PATCH", "/categories/"+child.ID.String(), map[string]any{"parent_id": parent, "title": f.prefix + " renamed"}), 200)
		if node.Title != f.prefix+" renamed" || (node.Parent == nil) != (parent == nil) || parent != nil && *node.Parent != *parent {
			t.Fatalf("move result: %+v", node)
		}
	}
	for _, active := range []bool{false, true} {
		node := catalogDecode[catalogCategory](t, f.change(t, "PATCH", "/categories/"+b.ID.String(), map[string]bool{"is_active": active}), 200)
		if len(node.Children) != 1 || !node.Children[0].Active || node.Children[0].Effective != active {
			t.Fatalf("stored vs effective category state: %+v", node)
		}
	}
	public := catalogDecode[[]catalogCategory](t, f.readPublic(t, "/categories"), 200)
	if slices.ContainsFunc(public, func(n catalogCategory) bool { return strings.HasPrefix(n.Title, f.prefix) }) {
		t.Fatal("empty branches are visible publicly")
	}
}

func (f catalogHTTPFixture) authorizationMatrix(t *testing.T) {
	customer := f.e.client(t, true)
	id, code := f.e.challenge(t, customer, "/auth/register", f.prefix+"-customer@example.test", "")
	other := f.e.verify(t, customer, id, code)
	absent := uuid.NewString()
	count := func() int {
		var n int
		mustE2E(t, f.e.pool.QueryRow(f.e.ctx, `SELECT (SELECT count(*) FROM catalog.categories)
   +(SELECT count(*) FROM catalog.products)+(SELECT count(*) FROM media.images)`).Scan(&n))
		return n
	}
	before := count()
	for _, route := range []struct {
		method, path string
		write        bool
	}{
		{"GET", "/categories", false}, {"GET", "/products", false}, {"GET", "/products/" + absent, false}, {"GET", "/images", false},
		{"POST", "/categories", true}, {"PATCH", "/categories/" + absent, true}, {"POST", "/products", true},
		{"PATCH", "/products/" + absent, true}, {"POST", "/images", true}, {"DELETE", "/images/" + absent, true},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			call := func(client *http.Client, origin, csrf string) e2eResponse {
				return f.e.request(t, client, route.method, catalogAdminPath+route.path, e2eRequest{origin: origin, csrf: csrf})
			}
			expectHTTP(t, call(f.public, allowedOrigin, ""), 401, "unauthorized")
			expectHTTP(t, call(customer, allowedOrigin, other.csrf), 403, "account_forbidden")
			if !route.write {
				want := 200
				if strings.HasSuffix(route.path, absent) {
					want = 404
				}
				expectHTTP(t, call(f.admin, "", ""), want, "")
				return
			}
			for _, csrf := range []string{"", "invalid", other.csrf} {
				expectHTTP(t, call(f.admin, allowedOrigin, csrf), 403, "csrf_invalid")
			}
			for _, origin := range []string{"", "https://untrusted.example"} {
				expectHTTP(t, call(f.admin, origin, f.session.csrf), 403, "origin_not_allowed")
			}
			// With all middleware checks satisfied, the empty or nonexistent request reaches the handler.
			want := 415
			if route.method == "DELETE" {
				want = 404
			}
			expectHTTP(t, call(f.admin, allowedOrigin, f.session.csrf), want, "")
		})
	}
	if count() != before {
		t.Fatal("authorization matrix changed persisted state")
	}
}

func (f catalogHTTPFixture) productLifecycle(t *testing.T) {
	root := f.newCategory(t, f.prefix+" lifecycle", nil)
	child := f.newCategory(t, f.prefix+" tier 2", &root.ID)
	leaf := f.newCategory(t, f.prefix+" tier 3", &child.ID)
	alternative := f.newCategory(t, f.prefix+" alternative", nil)
	a, b := f.upload(t, catalogPNG(t)), f.upload(t, catalogPNG(t))
	product := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
		"title": f.prefix + " lifecycle product", "price": 100, "unit": "piece", "description": "Initial", "weight_grams": 125,
		"nutrition":    map[string]string{"calories": "320.50", "protein": "5.2"},
		"category_ids": []uuid.UUID{leaf.ID, alternative.ID}, "image_ids": []uuid.UUID{b.ID, a.ID},
	}), 201)
	id := product.ID
	path := "/products/" + id.String()
	if product.Active || product.Visible || product.Price != 100 || product.Weight == nil || *product.Weight != 125 ||
		product.Description == nil || *product.Description != "Initial" || len(product.Categories) != 2 {
		t.Fatalf("created product: %+v", product)
	}
	assertGallery := func(p catalogProduct, ids ...uuid.UUID) {
		t.Helper()
		if len(p.Images) != len(ids) {
			t.Fatalf("gallery size: %+v", p.Images)
		}
		for i, id := range ids {
			if p.Images[i].ID != id || p.Images[i].Position != i {
				t.Fatalf("gallery order: %+v", p.Images)
			}
		}
	}
	assertGallery(f.product(t, id), b.ID, a.ID)
	expectHTTP(t, f.readPublic(t, path), 404, "not_found")
	assertTime := func(before, after catalogProduct) {
		t.Helper()
		if !after.Updated.After(before.Updated) {
			t.Fatalf("aggregate timestamp did not advance: %v -> %v", before.Updated, after.Updated)
		}
	}
	active := f.patch(t, id, map[string]bool{"is_active": true})
	assertTime(product, active)
	if !active.Active || !active.Visible {
		t.Fatal("activation did not publish")
	}
	tree := catalogDecode[[]catalogCategory](t, f.readPublic(t, "/categories"), 200)
	i := slices.IndexFunc(tree, func(n catalogCategory) bool { return n.ID == root.ID })
	if i < 0 || len(tree[i].Children) != 1 || len(tree[i].Children[0].Children) != 1 || tree[i].Children[0].Children[0].ID != leaf.ID {
		t.Fatal("public ancestors missing")
	}
	assertGallery(catalogDecode[catalogProduct](t, f.readPublic(t, path), 200), b.ID, a.ID)
	page := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, "/products?category_id="+root.ID.String()), 200)
	if len(page.Items) != 1 || page.Items[0].ID != id {
		t.Fatal("public tree and listing disagree")
	}

	scalar := f.patch(t, id, map[string]any{"price": 104, "title": f.prefix + " renamed product", "unit": "set", "description": nil, "weight_grams": nil})
	assertTime(active, scalar)
	if scalar.Price != 104 || scalar.Title != f.prefix+" renamed product" || scalar.Unit != "set" || scalar.Description != nil || scalar.Weight != nil {
		t.Fatalf("scalar PATCH: %+v", scalar)
	}
	partial := f.patch(t, id, map[string]any{"nutrition": map[string]any{"calories": "0", "fat": "0.01"}})
	assertTime(scalar, partial)
	if valueAt(partial, "protein") != "5.20" || valueAt(partial, "calories") != "0.00" || valueAt(partial, "fat") != "0.01" {
		t.Fatalf("partial nutrition: %+v", partial.Nutrition)
	}
	changed := f.patch(t, id, map[string]any{"image_ids": []uuid.UUID{a.ID, b.ID}})
	assertTime(partial, changed)
	assertGallery(changed, a.ID, b.ID)
	unchanged := f.patch(t, id, map[string]any{"image_ids": []uuid.UUID{a.ID, b.ID}})
	if !unchanged.Updated.Equal(changed.Updated) {
		t.Fatal("no-op advanced aggregate timestamp")
	}

	expectHTTP(t, f.change(t, "PATCH", "/categories/"+root.ID.String(), map[string]bool{"is_active": false}), 200, "")
	stillPublic := catalogDecode[catalogProduct](t, f.readPublic(t, path), 200)
	if len(stillPublic.Categories) != 1 || stillPublic.Categories[0].ID != alternative.ID {
		t.Fatal("alternative membership did not preserve visibility")
	}
	expectHTTP(t, f.change(t, "PATCH", "/categories/"+alternative.ID.String(), map[string]bool{"is_active": false}), 200, "")
	expectHTTP(t, f.readPublic(t, path), 404, "not_found")
	hidden := f.product(t, id)
	if !hidden.Active || hidden.Visible || !hidden.Updated.Equal(unchanged.Updated) {
		t.Fatalf("category mutation changed stored product: %+v", hidden)
	}
	expectHTTP(t, f.change(t, "PATCH", path, map[string]bool{"is_active": true}), 409, "publication_requirements_not_met")
	byPrice := f.patch(t, id, map[string]any{"price": 105, "description": "Hidden update"})
	if byPrice.Visible || !byPrice.Active || byPrice.Price != 105 {
		t.Fatal("hidden active price update changed publication")
	}
	expectHTTP(t, f.change(t, "PATCH", "/categories/"+root.ID.String(), map[string]bool{"is_active": true}), 200, "")
	expectHTTP(t, f.readPublic(t, path), 200, "")
	moved := f.patch(t, id, map[string]any{"category_ids": []uuid.UUID{leaf.ID}})
	assertTime(byPrice, moved)
	expectHTTP(t, f.change(t, "PATCH", path, map[string]any{"category_ids": []uuid.UUID{}, "price": 999}), 409, "publication_requirements_not_met")
	expectHTTP(t, f.change(t, "PATCH", path, map[string]any{"image_ids": []uuid.UUID{}}), 409, "publication_requirements_not_met")
	failed := f.product(t, id)
	if failed.Price != 105 || !failed.Updated.Equal(moved.Updated) || len(failed.Categories) != 1 {
		t.Fatalf("rejected patch changed data: %+v", failed)
	}
	imagePath := "/images/" + a.ID.String()
	expectHTTP(t, f.change(t, "DELETE", imagePath, nil), 409, "image_referenced")
	imageBefore, err := f.e.imageRepo.GetByID(f.e.ctx, a.ID)
	mustE2E(t, err)
	if imageBefore.Status != "ready" || imageBefore.DeletedAt != nil {
		t.Fatal("reference conflict changed image state")
	}
	off := f.patch(t, id, map[string]any{"is_active": false, "image_ids": []uuid.UUID{}, "category_ids": []uuid.UUID{}})
	assertGallery(off)
	if off.Active || off.Visible || len(off.Categories) != 0 {
		t.Fatal("deactivate and detach failed")
	}
	for range 2 {
		expectHTTP(t, f.change(t, "DELETE", imagePath, nil), 204, "")
	}
	expectHTTP(t, f.e.request(t, f.public, "GET", imagePath, e2eRequest{}), 404, "not_found")
	row, err := f.e.imageRepo.GetByID(f.e.ctx, a.ID)
	mustE2E(t, err)
	if row.Status != "deleted" || row.DeletedAt == nil || row.ObjectDeletedAt != nil {
		t.Fatalf("unexpected logical deletion: %+v", row)
	}
	changedObject, err := f.e.images.CleanupObject(f.e.ctx, a.ID)
	mustE2E(t, err)
	row, err = f.e.imageRepo.GetByID(f.e.ctx, a.ID)
	mustE2E(t, err)
	if !changedObject || row.ObjectDeletedAt == nil || row.ObjectDeletedAt.Before(*row.DeletedAt) {
		t.Fatal("cleanup failed to confirm deletion")
	}
	_, err = f.e.objectClient.StatObject(f.e.ctx, f.e.objectBucket, row.ObjectKey, minio.StatObjectOptions{})
	if code := minio.ToErrorResponse(err).Code; code != "NoSuchKey" && code != "NotFound" {
		t.Fatalf("object still accessible or unexpected S3 error: %v", err)
	}
	result, err := f.e.images.CleanupObject(f.e.ctx, a.ID)
	mustE2E(t, err)
	if result {
		t.Fatal("repeat cleanup modified metadata")
	}
	expectHTTP(t, f.change(t, "DELETE", "/images/"+b.ID.String(), nil), 204, "")
}

func valueAt(p catalogProduct, key string) string {
	if v := p.Nutrition[key]; v != nil {
		return *v
	}
	return ""
}

func (f catalogHTTPFixture) productValidation(t *testing.T) {
	category := f.newCategory(t, f.prefix+" validation", nil)
	ready := f.upload(t, catalogPNG(t))
	stateImage := func(status, visibility string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		_, err := f.e.pool.Exec(f.e.ctx, `INSERT INTO media.images(id,uploaded_by,object_key,visibility,status,content_type,size_bytes,upload_completed,deleted_at)
   VALUES($1,$2,$3,$4,$5,CASE WHEN $5='ready' THEN 'image/png' END,CASE WHEN $5='ready' THEN 1 END,$5='ready',
   CASE WHEN $5='deleted' THEN clock_timestamp() END)`, id, f.session.account.ID, id.String(), visibility, status)
		mustE2E(t, err)
		return id
	}
	private, pending, deleted := stateImage("ready", "private"), stateImage("pending", "public"), stateImage("deleted", "public")
	counts := func() (out [4]int) {
		t.Helper()
		mustE2E(t, f.e.pool.QueryRow(f.e.ctx, `SELECT (SELECT count(*) FROM catalog.products), (SELECT count(*) FROM catalog.nutrition_facts),
   (SELECT count(*) FROM catalog.product_categories),(SELECT count(*) FROM catalog.product_images)`).Scan(&out[0], &out[1], &out[2], &out[3]))
		return out
	}
	before := counts()
	for _, tc := range []struct {
		name, field string
		value       any
		status      int
		code        string
	}{
		{"zero price", "price", 0, 400, "invalid_request"}, {"invalid unit", "unit", "kg", 400, "invalid_request"},
		{"missing unit", "unit", nil, 400, "invalid_request"}, {"invalid category", "category_ids", []string{"bad"}, 400, "invalid_request"},
		{"missing category", "category_ids", []uuid.UUID{uuid.New()}, 404, "not_found"},
		{"invalid image", "image_ids", []string{"bad"}, 400, "invalid_request"},
		{"missing image", "image_ids", []uuid.UUID{ready.ID, uuid.New()}, 404, "not_found"},
		{"private image", "image_ids", []uuid.UUID{private}, 404, "not_found"},
		{"pending image", "image_ids", []uuid.UUID{pending}, 409, "image_not_ready"},
		{"deleted image", "image_ids", []uuid.UUID{deleted}, 409, "image_not_ready"},
		{"duplicate memberships", "category_ids", []uuid.UUID{category.ID, category.ID}, 400, "invalid_request"},
		{"duplicate images", "image_ids", []uuid.UUID{ready.ID, ready.ID}, 400, "invalid_request"},
		{"excessive images", "image_ids", []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}, 400, "image_limit_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"title": f.prefix + " failed", "price": 100, "unit": "piece", "category_ids": []uuid.UUID{category.ID},
				"image_ids": []uuid.UUID{ready.ID}, "nutrition": map[string]string{"protein": "5.20"}}
			if tc.value == nil {
				delete(fields, tc.field)
			} else {
				fields[tc.field] = tc.value
			}
			expectHTTP(t, f.change(t, "POST", "/products", fields), tc.status, tc.code)
			if after := counts(); after != before {
				t.Fatalf("rollback counts %v -> %v", before, after)
			}
		})
	}
	row, err := f.e.imageRepo.GetByID(f.e.ctx, ready.ID)
	mustE2E(t, err)
	if row.Status != "ready" {
		t.Fatal("failed product creation removed uploaded image")
	}
	p := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{"title": f.prefix + " minimal", "price": 1, "unit": "piece"}), 201)
	if p.Active || p.Visible || p.Description != nil || p.Weight != nil || p.Nutrition != nil {
		t.Fatal("unexpected minimal product defaults")
	}
	expectHTTP(t, f.change(t, "PATCH", "/products/"+p.ID.String(), map[string]bool{"is_active": true}), 409, "publication_requirements_not_met")
	f.patch(t, p.ID, map[string]any{"category_ids": []uuid.UUID{category.ID}})
	expectHTTP(t, f.change(t, "PATCH", "/products/"+p.ID.String(), map[string]bool{"is_active": true}), 409, "publication_requirements_not_met")
	ok := f.patch(t, p.ID, map[string]any{"is_active": true, "category_ids": []uuid.UUID{category.ID}, "image_ids": []uuid.UUID{ready.ID}})
	if !ok.Visible {
		t.Fatal("combined activation failed")
	}

	for _, text := range []string{"0", "0.01", "5.20", "100.00", "320.50", "99999.99"} {
		t.Run("nutrition "+text, func(t *testing.T) {
			f.patch(t, p.ID, map[string]any{"nutrition": map[string]any{"calories": text, "protein": "100.00"}})
			stored := f.product(t, p.ID)
			want := text
			if text == "0" {
				want = "0.00"
			}
			var exact string
			mustE2E(t, f.e.pool.QueryRow(f.e.ctx, "SELECT calories::text FROM catalog.nutrition_facts WHERE product_id=$1", p.ID).Scan(&exact))
			if valueAt(stored, "calories") != want || valueAt(stored, "protein") != "100.00" || exact != want {
				t.Fatalf("round trip of %s: HTTP %s, SQL %s", text, valueAt(stored, "calories"), exact)
			}
		})
	}
	for _, bad := range []any{"-1", "1.001", "100000.00", "1e2", " 1", 1.5} {
		before := f.product(t, p.ID)
		expectHTTP(t, f.change(t, "PATCH", "/products/"+p.ID.String(), map[string]any{"nutrition": map[string]any{"calories": bad}}), 400, "invalid_request")
		after := f.product(t, p.ID)
		if valueAt(after, "calories") != valueAt(before, "calories") || !after.Updated.Equal(before.Updated) {
			t.Fatal("invalid nutrition changed data")
		}
	}
	cleared := f.patch(t, p.ID, map[string]any{"nutrition": map[string]any{"calories": nil}})
	if valueAt(cleared, "calories") != "" || valueAt(cleared, "protein") != "100.00" {
		t.Fatal("nested null did not clear only selected value")
	}
	if f.patch(t, p.ID, map[string]any{"nutrition": map[string]any{"protein": nil}}).Nutrition != nil {
		t.Fatal("all-null row was retained")
	}
	f.patch(t, p.ID, map[string]any{"nutrition": map[string]any{"fat": "1.01"}})
	if f.patch(t, p.ID, map[string]any{"nutrition": nil}).Nutrition != nil {
		t.Fatal("nutrition null did not remove row")
	}
}

func (f catalogHTTPFixture) listMatrix(t *testing.T) {
	root := f.newCategory(t, f.prefix+" search", nil)
	branch := f.newCategory(t, f.prefix+" subcategory", &root.ID)
	imageID := f.upload(t, catalogPNG(t)).ID
	title := f.prefix + " Мёд%_!"
	var ids []uuid.UUID
	for range 5 {
		p := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
			"title": title, "price": 123, "unit": "piece", "image_ids": []uuid.UUID{imageID}, "category_ids": []uuid.UUID{root.ID, branch.ID},
		}), 201)
		ids = append(ids, p.ID)
		f.patch(t, p.ID, map[string]bool{"is_active": true})
	}
	// Equal timestamps give the newest ordering a real UUID tie to break.
	_, err := f.e.pool.Exec(f.e.ctx, "UPDATE catalog.products SET created_at='2026-01-01T00:00:00Z' WHERE id=ANY($1::uuid[])", ids)
	mustE2E(t, err)
	distractor := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
		"title": f.prefix + " МёдAB!", "price": 123, "unit": "piece", "image_ids": []uuid.UUID{imageID}, "category_ids": []uuid.UUID{branch.ID},
	}), 201)
	f.patch(t, distractor.ID, map[string]bool{"is_active": true})
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	filter := "/products?category_id=" + root.ID.String() + "&q=" + url.QueryEscape("МЁД%_!")
	for _, sortOrder := range []string{"newest", "title_asc", "title_desc", "price_asc", "price_desc"} {
		t.Run(sortOrder, func(t *testing.T) {
			want := slices.Clone(ids)
			if sortOrder == "newest" || strings.HasSuffix(sortOrder, "desc") {
				slices.Reverse(want)
			}
			var got []uuid.UUID
			for offset := 0; offset <= 6; offset += 2 {
				path := fmt.Sprintf("%s&sort=%s&offset=%d&limit=2", filter, sortOrder, offset)
				page := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, path), 200)
				if page.Pagination.Offset != offset || page.Pagination.Limit != 2 || page.Pagination.More != (offset+2 < len(want)) || page.Items == nil {
					t.Fatalf("page metadata: %+v", page)
				}
				for _, p := range page.Items {
					got = append(got, p.ID)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("pagination result %v, want %v", got, want)
			}
		})
	}
	full := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, "/products?category_id="+root.ID.String()+"&q="), 200)
	if len(full.Items) != 6 || full.Pagination.Limit != 20 || full.Pagination.More {
		t.Fatalf("default page %+v", full.Pagination)
	}
	for _, literal := range []string{"%", "_", "!"} {
		result := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, "/products?category_id="+root.ID.String()+"&q="+url.QueryEscape(literal)), 200)
		want := 5
		if literal == "!" {
			want = 6
		}
		if len(result.Items) != want {
			t.Fatalf("literal search %q got %d, want %d", literal, len(result.Items), want)
		}
	}
	for _, bad := range []string{"limit=0", "limit=101", "offset=-1", "offset=10001", "offset=99999999999999999", "sort=unknown", "q=" + strings.Repeat("a", 201)} {
		expectHTTP(t, f.readPublic(t, "/products?"+bad), 400, "invalid_request")
	}
	expectHTTP(t, f.readPublic(t, "/products?q="+strings.Repeat("a", 200)+"&limit=100"), 200, "")
	empty := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, "/products?category_id="+uuid.NewString()), 200)
	if len(empty.Items) != 0 || empty.Items == nil {
		t.Fatal("unknown category must yield an empty array")
	}
	expectHTTP(t, f.change(t, "PATCH", "/categories/"+root.ID.String(), map[string]bool{"is_active": false}), 200, "")
	expectHTTP(t, f.readPublic(t, "/products/"+ids[0].String()), 404, "not_found")
	hidden := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, filter), 200)
	if len(hidden.Items) != 0 {
		t.Fatal("hidden items remained in list")
	}
	admin := catalogDecode[catalogPage[catalogProduct]](t, f.change(t, "GET", filter+"&is_active=true", nil), 200)
	if len(admin.Items) != 5 || slices.ContainsFunc(admin.Items, func(p catalogProduct) bool { return p.Visible || !p.Active }) {
		t.Fatal("admin filtering confused stored and effective activity")
	}

	t.Run("two references keep the shared image", func(t *testing.T) {
		path := "/images/" + imageID.String()
		expectHTTP(t, f.change(t, "DELETE", path, nil), 409, "image_referenced")
		for _, id := range append(slices.Clone(ids), distractor.ID) {
			f.patch(t, id, map[string]any{"is_active": false, "image_ids": []uuid.UUID{}})
			if id == ids[0] {
				expectHTTP(t, f.change(t, "DELETE", path, nil), 409, "image_referenced")
			}
		}
		expectHTTP(t, f.change(t, "DELETE", path, nil), 204, "")
	})
}

func (f catalogHTTPFixture) multipartMatrix(t *testing.T) {
	pngData := catalogPNG(t)
	var before int
	mustE2E(t, f.e.pool.QueryRow(f.e.ctx, "SELECT count(*) FROM media.images WHERE uploaded_by=$1", f.session.account.ID).Scan(&before))
	objects := imageObjectCount(t, f.e)
	for _, tc := range []struct {
		name   string
		parts  [][]byte
		status int
	}{
		{"missing file", nil, 400}, {"empty file", [][]byte{{}}, 400}, {"double file", [][]byte{pngData, pngData}, 400},
		{"unsupported GIF", [][]byte{[]byte("GIF89a")}, 400}, {"invalid PNG", [][]byte{pngData[:12]}, 400},
		{"oversized file", [][]byte{bytes.Repeat([]byte{1}, 4097)}, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, media := catalogMultipart(t, tc.parts...)
			expectHTTP(t, f.multipart(t, body, media), tc.status, "")
		})
	}
	body, media := catalogMultipart(t, pngData)
	expectHTTP(t, f.multipart(t, bytes.NewReader(body.Bytes()[:body.Len()-12]), media), 400, "invalid_request")
	expectHTTP(t, f.multipart(t, bytes.NewReader(body.Bytes()), "multipart/form-data"), 400, "invalid_request")
	expectHTTP(t, f.multipart(t, bytes.NewReader(body.Bytes()), "image/png"), 415, "unsupported_media_type")
	epilogue := bytes.NewReader(bytes.Repeat([]byte(" "), 70<<10))
	expectHTTP(t, f.multipart(t, io.MultiReader(bytes.NewReader(body.Bytes()), epilogue), media), 413, "payload_too_large")
	var wide bytes.Buffer
	mustE2E(t, png.Encode(&wide, image.NewGray(image.Rect(0, 0, 17, 1))))
	oversized, contentType := catalogMultipart(t, wide.Bytes())
	expectHTTP(t, f.multipart(t, oversized, contentType), 400, "invalid_request")
	var after int
	mustE2E(t, f.e.pool.QueryRow(f.e.ctx, "SELECT count(*) FROM media.images WHERE uploaded_by=$1", f.session.account.ID).Scan(&after))
	if before != after || objects != imageObjectCount(t, f.e) {
		t.Fatal("rejected multipart left database rows or stored objects")
	}
	uploaded := f.upload(t, pngData)
	path := "/images/" + uploaded.ID.String()
	response, err := f.public.Get(f.e.server.URL + "/api/v1" + path)
	mustE2E(t, err)
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	mustE2E(t, err)
	if response.StatusCode != 200 || response.Header.Get("Content-Type") != "image/png" || uploaded.ContentType != "image/png" ||
		response.ContentLength != uploaded.SizeBytes || int64(len(data)) != uploaded.SizeBytes ||
		response.Header.Get("X-Content-Type-Options") != "nosniff" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("binary output mismatch: %d %v size=%d", response.StatusCode, response.Header, uploaded.SizeBytes)
	}
	result, err := png.Decode(bytes.NewReader(data))
	mustE2E(t, err)
	_, _, _, alpha := result.At(0, 0).RGBA()
	if alpha != 80*257 {
		t.Fatalf("PNG alpha lost: %d", alpha)
	}
	expectHTTP(t, f.e.request(t, f.public, "GET", "/images/bad", e2eRequest{}), 400, "invalid_request")
}

func (f catalogHTTPFixture) libraryMatrix(t *testing.T) {
	a, b := f.upload(t, catalogPNG(t)), f.upload(t, catalogPNG(t))
	// A SQL Chat fixture checks reference detection. Chat has no production writer.
	var message uuid.UUID
	mustE2E(t, f.e.pool.QueryRow(f.e.ctx, `WITH o AS (
   INSERT INTO orders.orders(user_id,order_number,type,recipient_name,recipient_phone,description,idempotency_key,request_hash)
   VALUES ($1,$2,'custom','Name','Phone','Description',uuidv7(),'hash') RETURNING id
  ), c AS (INSERT INTO chat.chats(order_id) SELECT id FROM o RETURNING id)
  INSERT INTO chat.messages(chat_id,sender_id,content,client_message_id)
  SELECT id,$1,'Fixture',uuidv7() FROM c RETURNING id`, f.session.account.ID, f.prefix+"-image").Scan(&message))
	_, err := f.e.pool.Exec(f.e.ctx, "INSERT INTO chat.message_attachments(message_id,image_id) VALUES($1,$2)", message, a.ID)
	mustE2E(t, err)
	type libraryItem struct {
		catalogUploaded
		Referenced bool `json:"is_referenced"`
	}
	read := func(path string) catalogPage[libraryItem] {
		t.Helper()
		response := f.change(t, "GET", path, nil)
		for _, secret := range []string{"object_key", "bucket", "uploaded_by", "credentials"} {
			if bytes.Contains(response.body, []byte(secret)) {
				t.Fatalf("library disclosed %s", secret)
			}
		}
		return catalogDecode[catalogPage[libraryItem]](t, response, 200)
	}
	page := read("/images?limit=100")
	if !slices.ContainsFunc(page.Items, func(i libraryItem) bool { return i.ID == a.ID && i.Referenced }) ||
		!slices.ContainsFunc(page.Items, func(i libraryItem) bool { return i.ID == b.ID && !i.Referenced }) {
		t.Fatal("library reference projection is incorrect")
	}
	unused := read("/images?unused_only=true&limit=100")
	if slices.ContainsFunc(unused.Items, func(i libraryItem) bool { return i.ID == a.ID }) {
		t.Fatal("Chat reference ignored by unused_only")
	}
	one, two := read("/images?limit=1"), read("/images?limit=1&offset=1")
	if len(one.Items) != 1 || len(two.Items) != 1 || one.Items[0].ID == two.Items[0].ID || !one.Pagination.More || two.Pagination.Offset != 1 {
		t.Fatal("library pagination unstable")
	}

	product := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
		"title": f.prefix + " Chat and Catalog", "price": 1, "unit": "piece", "image_ids": []uuid.UUID{a.ID},
	}), 201)
	path := "/images/" + a.ID.String()
	expectHTTP(t, f.change(t, "DELETE", path, nil), 409, "image_referenced")
	f.patch(t, product.ID, map[string]any{"image_ids": []uuid.UUID{}})
	expectHTTP(t, f.change(t, "DELETE", path, nil), 409, "image_referenced")
	_, err = f.e.pool.Exec(f.e.ctx, "DELETE FROM chat.message_attachments WHERE message_id=$1 AND image_id=$2", message, a.ID)
	mustE2E(t, err)
	expectHTTP(t, f.change(t, "DELETE", path, nil), 204, "")
	if slices.ContainsFunc(read("/images?limit=100").Items, func(i libraryItem) bool { return i.ID == a.ID }) {
		t.Fatal("deleted image leaked through library")
	}
	expectHTTP(t, f.change(t, "DELETE", "/images/"+uuid.NewString(), nil), 404, "not_found")
	empty := read("/images?limit=1&offset=10000")
	if len(empty.Items) != 0 || empty.Items == nil || empty.Pagination.More {
		t.Fatal("empty image page has an unexpected shape")
	}
}
