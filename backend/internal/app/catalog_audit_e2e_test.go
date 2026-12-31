package app

import (
	"bytes"
	"context"
	"errors"
	"github.com/google/uuid"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func testCatalogAuditRegressions(t *testing.T) {
	e, _ := newE2EAPI(t)
	f := newCatalogHTTPFixture(t, e)
	t.Run("multipart cancellation during staging", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("TMPDIR", dir)
		body, media := catalogMultipart(t, catalogPNG(t))
		data := body.Bytes()
		trailer := bytes.LastIndex(data, []byte("\r\n--"))
		if trailer < 0 {
			t.Fatal("missing fixture trailer")
		}
		initial := imageObjectCount(t, e)
		type pending struct {
			cancel context.CancelFunc
			done   <-chan error
		}
		start := func() pending {
			ctx, cancel := context.WithCancel(e.ctx)
			t.Cleanup(cancel)
			reader, writer := io.Pipe()
			t.Cleanup(func() { _ = writer.Close() })
			req, err := http.NewRequestWithContext(ctx, "POST", e.server.URL+"/api/v1"+catalogAdminPath+"/images", reader)
			mustE2E(t, err)
			req.Header.Set("Content-Type", media)
			req.Header.Set("Origin", allowedOrigin)
			req.Header.Set("X-CSRF-Token", f.session.csrf)
			result := make(chan error, 1)
			go func() {
				res, err := f.admin.Do(req)
				if res != nil {
					_ = res.Body.Close()
				}
				result <- err
			}()
			go func() { _, _ = writer.Write(data[:trailer]); <-ctx.Done(); _ = writer.CloseWithError(ctx.Err()) }()
			return pending{cancel, result}
		}
		count := func(want int) {
			t.Helper()
			timer := time.NewTimer(4 * time.Second)
			defer timer.Stop()
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for {
				files, err := filepath.Glob(filepath.Join(dir, "sloy-catalog-upload-*"))
				mustE2E(t, err)
				if len(files) == want {
					return
				}
				select {
				case <-tick.C:
				case <-timer.C:
					t.Fatalf("staging files=%d want=%d", len(files), want)
				}
			}
		}
		one := start()
		count(1)
		one.cancel()
		if err := <-one.done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel result: %v", err)
		}
		count(0)
		first, second := start(), start()
		count(2)
		for _, upload := range []pending{first, second} {
			upload.cancel()
			if err := <-upload.done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		count(0)
		var rows int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM media.images WHERE uploaded_by=$1", f.session.account.ID).Scan(&rows))
		if rows != 0 || imageObjectCount(t, e) != initial {
			t.Fatal("canceled multipart left rows or objects")
		}
		f.upload(t, catalogPNG(t))
	})
	t.Run("Redis outage fails closed for Catalog", func(t *testing.T) {
		expectHTTP(t, f.change(t, "GET", "/products", nil), 200, "")
		mustE2E(t, e.redis.Close())
		expectHTTP(t, f.change(t, "GET", "/products", nil), 503, "service_unavailable")
		expectHTTP(t, f.change(t, "POST", "/categories", map[string]string{"title": f.prefix + " rejected"}), 503, "service_unavailable")
		expectHTTP(t, f.readPublic(t, "/products"), 200, "")
		var count int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM catalog.categories WHERE title=$1", f.prefix+" rejected").Scan(&count))
		if count != 0 {
			t.Fatal("write reached Catalog during Redis outage")
		}
	})
}

func testCatalogLegacyRepair(t *testing.T, e *e2eAPI) {
	f := newCatalogHTTPFixture(t, e)
	t.Run("admin repair of stored nutrition", func(t *testing.T) {
		p := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
			"title": f.prefix + " nutrition", "price": 100, "unit": "piece",
		}), 201)
		_, err := e.pool.Exec(e.ctx, "INSERT INTO catalog.nutrition_facts(product_id,protein) VALUES ($1,101.00)", p.ID)
		mustE2E(t, err)
		path := "/products/" + p.ID.String()
		expectHTTP(t, f.change(t, "GET", path, nil), 400, "invalid_request")
		expectHTTP(t, f.change(t, "PATCH", path, map[string]int{"price": 150}), 400, "invalid_request")
		got := f.patch(t, p.ID, map[string]any{"nutrition": nil})
		if got.Nutrition != nil || got.Price != 100 || !got.Updated.After(p.Updated) {
			t.Fatalf("unexpected repaired product: %+v", got)
		}
		expectHTTP(t, f.change(t, "GET", path, nil), 200, "")
	})
	t.Run("public image readiness and repair", func(t *testing.T) {
		ready := f.upload(t, catalogPNG(t))
		category := f.newCategory(t, f.prefix+" readiness", nil)
		p := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
			"title": f.prefix + " gallery", "price": 100, "unit": "piece", "category_ids": []uuid.UUID{category.ID},
		}), 201)
		type historical struct {
			status, mime, visibility  string
			complete                  bool
			attachStatus, imageStatus int
		}
		cases := []historical{
			{"ready", "image/png", "public", false, 409, 404},
			{"ready", "image/gif", "public", true, 500, 500},
			{"ready", "image/png", "private", true, 404, 404},
			{"pending", "image/png", "public", false, 409, 404},
			{"deleted", "image/png", "public", false, 409, 404},
		}
		legacy := make([]uuid.UUID, len(cases))
		for i := range legacy {
			legacy[i] = uuid.New()
		}
		// Activation returns the first rejected attachment in UUID lock order.
		slices.SortFunc(legacy, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		for i, tc := range cases {
			id := legacy[i]
			_, err := e.pool.Exec(e.ctx, `INSERT INTO media.images(id,uploaded_by,object_key,visibility,status,
    content_type,size_bytes,upload_completed,deleted_at)
    VALUES($1,$2,$3,$4,$5,$6,10,$7,CASE WHEN $5='deleted' THEN now() END)`,
				id, f.session.account.ID, id.String(), tc.visibility, tc.status, tc.mime, tc.complete)
			mustE2E(t, err)
			expectHTTP(t, f.change(t, "PATCH", "/products/"+p.ID.String(), map[string]any{"image_ids": []uuid.UUID{id}}), tc.attachStatus, "")
			expectHTTP(t, e.request(t, f.public, "GET", "/images/"+id.String(), e2eRequest{}), tc.imageStatus, "")
		}
		// Model preexisting links and a stored active flag without weakening constraints.
		_, err := e.pool.Exec(e.ctx, `WITH links AS (
   INSERT INTO catalog.product_images(product_id,image_id,sort_order)
   SELECT $1,id,ord::int-1 FROM unnest($2::uuid[]) WITH ORDINALITY AS items(id,ord)
  ) UPDATE catalog.products SET is_active=true WHERE id=$1`, p.ID, legacy)
		mustE2E(t, err)
		if admin := f.product(t, p.ID); admin.Visible || len(admin.Images) != len(legacy) {
			t.Fatalf("legacy admin projection: %+v", admin)
		}
		expectHTTP(t, f.readPublic(t, "/products/"+p.ID.String()), 404, "not_found")
		list := catalogDecode[catalogPage[catalogProduct]](t, f.readPublic(t, "/products?category_id="+category.ID.String()), 200)
		if len(list.Items) != 0 {
			t.Fatal("only-invalid gallery is visible")
		}
		if tree := catalogDecode[[]catalogCategory](t, f.readPublic(t, "/categories"), 200); slices.ContainsFunc(tree, func(n catalogCategory) bool { return n.ID == category.ID }) {
			t.Fatal("invalid gallery makes category public")
		}
		library := catalogDecode[catalogPage[catalogUploaded]](t, f.change(t, "GET", "/images?limit=100", nil), 200)
		for _, i := range library.Items {
			if slices.Contains(legacy, i.ID) {
				t.Fatal("invalid image entered library")
			}
		}
		expectHTTP(t, f.change(t, "PATCH", "/products/"+p.ID.String(), map[string]bool{"is_active": true}), 409, "image_not_ready")
		f.patch(t, p.ID, map[string]any{"image_ids": []uuid.UUID{ready.ID}, "is_active": true})
		f.patch(t, p.ID, map[string]any{"is_active": true})
		expectHTTP(t, f.readPublic(t, "/products/"+p.ID.String()), 200, "")
		// Legacy invalid main image precedes a valid retained image in the stored gallery.
		_, err = e.pool.Exec(e.ctx, "INSERT INTO catalog.product_images(product_id,image_id,sort_order) VALUES($1,$2,0)", p.ID, legacy[0])
		mustE2E(t, err)
		_, err = e.pool.Exec(e.ctx, "UPDATE catalog.product_images SET sort_order=1 WHERE product_id=$1 AND image_id=$2", p.ID, ready.ID)
		mustE2E(t, err)
		detail := catalogDecode[catalogProduct](t, f.readPublic(t, "/products/"+p.ID.String()), 200)
		if len(detail.Images) != 1 || detail.Images[0].ID != ready.ID {
			t.Fatalf("mixed public gallery: %+v", detail.Images)
		}
		page := catalogDecode[catalogPage[struct {
			ImageID uuid.UUID `json:"image_id"`
		}]](t, f.readPublic(t, "/products?category_id="+category.ID.String()), 200)
		if len(page.Items) != 1 || page.Items[0].ImageID != ready.ID {
			t.Fatalf("mixed main image: %+v", page.Items)
		}
		reordered := f.patch(t, p.ID, map[string]any{"image_ids": []uuid.UUID{ready.ID, legacy[0]}})
		if !reordered.Visible || len(reordered.Images) != 2 || reordered.Images[0].ID != ready.ID {
			t.Fatal("pure reorder changed readiness")
		}
		f.patch(t, p.ID, map[string]any{"image_ids": []uuid.UUID{ready.ID}})
		_, err = e.pool.Exec(e.ctx, "INSERT INTO catalog.product_images(product_id,image_id,sort_order) VALUES($1,$2,1)", p.ID, legacy[0])
		mustE2E(t, err)
		off := f.patch(t, p.ID, map[string]any{"image_ids": []uuid.UUID{}, "is_active": false})
		if off.Visible || off.Active || len(off.Images) != 0 {
			t.Fatalf("invalid detach result: %+v", off)
		}
	})
}
