package app

import (
	"context"
	"net/http"
	"time"

	catalogrepo "github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func (f catalogHTTPFixture) concurrentHTTP(t *testing.T) {
	second := newCatalogHTTPFixture(t, f.e)
	category := f.newCategory(t, f.prefix+" concurrent", nil)
	otherCategory := f.newCategory(t, f.prefix+" concurrent alternate", nil)
	a, b := f.upload(t, catalogPNG(t)), f.upload(t, catalogPNG(t))
	product := catalogDecode[catalogProduct](t, f.change(t, "POST", "/products", map[string]any{
		"title": f.prefix + " concurrent product", "price": 1, "unit": "piece", "category_ids": []uuid.UUID{category.ID}, "image_ids": []uuid.UUID{a.ID, b.ID},
	}), 201)
	path := "/products/" + product.ID.String()
	type call struct {
		client       catalogHTTPFixture
		method, path string
		body         any
	}
	type result struct {
		response e2eResponse
		err      error
	}
	overlap := func(a, b call) (e2eResponse, e2eResponse) {
		t.Helper()
		start := make(chan struct{})
		send := func(c call, out chan<- result) {
			<-start
			response, err := f.e.send(c.client.admin, c.method, catalogAdminPath+c.path, e2eRequest{body: c.body, origin: allowedOrigin, csrf: c.client.session.csrf})
			out <- result{response, err}
		}
		left, right := make(chan result, 1), make(chan result, 1)
		go send(a, left)
		go send(b, right)
		close(start)
		x, y := <-left, <-right
		mustE2E(t, x.err)
		mustE2E(t, y.err)
		return x.response, y.response
	}
	for _, scenario := range []struct {
		name          string
		first, second map[string]any
		verify        func(catalogProduct) bool
	}{
		{"price and description", map[string]any{"price": 200}, map[string]any{"description": "Retained"}, func(p catalogProduct) bool {
			return p.Price == 200 && p.Description != nil && *p.Description == "Retained"
		}},
		{"independent nutrition fields", map[string]any{"nutrition": map[string]string{"calories": "10.01"}}, map[string]any{"nutrition": map[string]string{"protein": "2.25"}}, func(p catalogProduct) bool {
			return valueAt(p, "calories") == "10.01" && valueAt(p, "protein") == "2.25"
		}},
		{"category and price", map[string]any{"category_ids": []uuid.UUID{otherCategory.ID}}, map[string]any{"price": 250}, func(p catalogProduct) bool {
			return p.Price == 250 && len(p.Categories) == 1 && p.Categories[0].ID == otherCategory.ID
		}},
		{"reorder and replace", map[string]any{"image_ids": []uuid.UUID{b.ID, a.ID}}, map[string]any{"image_ids": []uuid.UUID{a.ID}}, func(p catalogProduct) bool {
			return len(p.Images) == 1 && p.Images[0].ID == a.ID || len(p.Images) == 2 && p.Images[0].ID == b.ID && p.Images[1].ID == a.ID
		}},
		{"activate and deactivate", map[string]any{"is_active": true}, map[string]any{"is_active": false}, func(p catalogProduct) bool { return p.Active == p.Visible }},
		{"no-op and actual update", map[string]any{"price": 250}, map[string]any{"description": "Updated"}, func(p catalogProduct) bool {
			return p.Price == 250 && p.Description != nil && *p.Description == "Updated"
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			a, b := overlap(call{f, http.MethodPatch, path, scenario.first}, call{second, http.MethodPatch, path, scenario.second})
			expectHTTP(t, a, 200, "")
			expectHTTP(t, b, 200, "")
			if stored := f.product(t, product.ID); !scenario.verify(stored) {
				t.Fatalf("committed aggregate: %+v", stored)
			}
		})
	}

	t.Run("attach versus delete uses production routes", func(t *testing.T) {
		image := f.upload(t, catalogPNG(t))
		imagePath := "/images/" + image.ID.String()
		x, y := overlap(
			call{f, http.MethodPatch, path, map[string]any{"image_ids": []uuid.UUID{image.ID}, "price": 300}},
			call{second, http.MethodDelete, imagePath, nil},
		)
		p := f.product(t, product.ID)
		row, err := f.e.imageRepo.GetByID(f.e.ctx, image.ID)
		mustE2E(t, err)
		switch y.status {
		case 204:
			expectHTTP(t, x, 409, "image_not_ready")
			if p.Price != 250 || slices.ContainsFunc(p.Images, func(i catalogGalleryItem) bool { return i.ID == image.ID }) || row.Status != "deleted" {
				t.Fatalf("delete won but attachment or scalar change persisted: %+v, %s", p, row.Status)
			}
		case 409:
			expectHTTP(t, y, 409, "image_referenced")
			expectHTTP(t, x, 200, "")
			if p.Price != 300 || len(p.Images) != 1 || p.Images[0].ID != image.ID || row.Status != "ready" {
				t.Fatal("committed attach did not protect ready image")
			}
			removed, err := f.e.images.CleanupObject(f.e.ctx, image.ID)
			mustE2E(t, err)
			if removed {
				t.Fatal("cleanup removed referenced object")
			}
		default:
			t.Fatalf("unexpected deletion: %d %s", y.status, y.body)
		}
	})
}

func (f catalogHTTPFixture) inFlightRevocation(t *testing.T) {
	// Separate session because Logout changes server-side state and clears its jar.
	actor := newCatalogHTTPFixture(t, f.e)
	repo := catalogrepo.NewPostgres(f.e.pool)
	manager := postgres.NewRootTxManager(f.e.pool)
	type pendingResult struct {
		response e2eResponse
		err      error
	}
	result := make(chan pendingResult, 1)
	title := actor.prefix + " admitted before logout"
	err := manager.WithTx(f.e.ctx, func(ctx context.Context) error {
		if err := repo.LockCategoryTree(ctx); err != nil {
			return err
		}
		go func() {
			response, err := f.e.send(actor.admin, "POST", catalogAdminPath+"/categories", e2eRequest{
				body: map[string]string{"title": title}, origin: allowedOrigin, csrf: actor.session.csrf,
			})
			result <- pendingResult{response, err}
		}()
		wait, cancel := context.WithTimeout(f.e.ctx, 5*time.Second)
		defer cancel()
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			var waiting bool
			err := f.e.pool.QueryRow(wait, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
     WHERE query LIKE '%pg_advisory_xact_lock(%' AND cardinality(pg_blocking_pids(pid))>0)`).Scan(&waiting)
			if err != nil {
				return err
			}
			if waiting {
				break
			}
			select {
			case <-wait.Done():
				return wait.Err()
			case <-tick.C:
			}
		}
		// Use a separate client carrying the original refresh cookie so this test
		// never modifies the waiting request's cookie jar.
		response := f.e.request(t, f.e.client(t, false), "POST", "/auth/logout", e2eRequest{
			origin: allowedOrigin, csrf: actor.session.csrf, cookies: []*http.Cookie{actor.session.refresh},
		})
		expectHTTP(t, response, 204, "")
		return nil
	})
	mustE2E(t, err)
	admitted := <-result
	mustE2E(t, admitted.err)
	created := catalogDecode[catalogCategory](t, admitted.response, 201)
	if created.Title != title {
		t.Fatal("wrong committed operation")
	}
	expectHTTP(t, f.e.request(t, actor.admin, "GET", catalogAdminPath+"/categories", e2eRequest{}), 401, "unauthorized")
}
