package app

import (
	"context"
	basketrepo "github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	basketdomain "github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
)

func testBasketConcurrent(t *testing.T, e *e2eAPI, d basketCatalogData) {
	first := basketRegister(t, e)
	e.clearCooldown(t, first.email)
	second := basketLogin(t, e, first.email, "/auth/login")
	if first.id == second.id || first.account.ID != second.account.ID {
		t.Fatal("expected independent sessions of one account")
	}
	for _, tc := range []struct {
		name        string
		left, right basketRequest
		empty       bool
		want        [2]int
	}{
		{"add-add", addBasketItem(d.x, 1), addBasketItem(d.x, 2), false, [2]int{2, 3}},
		{"set-set", setBasketItem(d.x, 3), setBasketItem(d.x, 4), false, [2]int{3, 4}},
		{"add-remove", addBasketItem(d.x, 1), removeBasketItem(d.x), false, [2]int{2, 0}},
		{"add-clear", addBasketItem(d.x, 1), clearBasket(), false, [2]int{2, 0}},
		{"empty-add-add", addBasketItem(d.x, 1), addBasketItem(d.x, 2), true, [2]int{1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := basketOK(t, basketCall(t, e, first, getBasket(), ""))
			view = basketOK(t, basketCall(t, e, first, clearBasket(), view.expected()))
			if !tc.empty {
				view = basketOK(t, basketCall(t, e, first, addBasketItem(d.x, 1), "empty"))
			}
			start := make(chan struct{})
			var result [2]chan struct {
				response e2eResponse
				err      error
			}
			browsers := [2]basketBrowser{first, second}
			for i, req := range [2]basketRequest{tc.left, tc.right} {
				result[i] = make(chan struct {
					response e2eResponse
					err      error
				}, 1)
				go func() {
					<-start
					response, err := e.send(browsers[i].client, req.method, req.path, basketInput(req, browsers[i], view.expected()))
					result[i] <- struct {
						response e2eResponse
						err      error
					}{response, err}
				}()
			}
			close(start)
			winner := -1
			var winningView basketHTTPView
			for i, ch := range result {
				got := <-ch
				mustE2E(t, got.err)
				if got.response.status == 200 {
					if winner != -1 {
						t.Fatal("both requests won the same revision")
					}
					winner = i
					winningView = basketOK(t, got.response)
				} else {
					expectHTTP(t, got.response, 409, "basket_revision_conflict")
				}
			}
			if winner == -1 {
				t.Fatal("no winner")
			}
			after := basketOK(t, basketCall(t, e, second, getBasket(), ""))
			if !reflect.DeepEqual(winningView, after) || after.Quantity != tc.want[winner] || after.expected() == view.expected() {
				t.Fatalf("winner %d, returned %+v, stored %+v", winner, winningView, after)
			}
			if after.Quantity == 0 {
				assertBasketView(t, e, first, after, kopecks(0), []string{"empty_basket"}, nil)
			} else {
				assertBasketView(t, e, first, after, kopecks(int64(after.Quantity)*100), nil, map[uuid.UUID]int{d.x: after.Quantity})
			}
		})
	}
}

func testBasketAccounts(t *testing.T, e *e2eAPI, d basketCatalogData, anonymizer *accounts.Anonymizer) {
	a, b := basketRegister(t, e), basketRegister(t, e)
	va := basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), "empty"))
	vb := basketOK(t, basketCall(t, e, b, addBasketItem(d.y, 2), "empty"))
	if va.expected() == vb.expected() {
		t.Fatal("different accounts have the same revision")
	}
	key, err := basketrepo.BasketKey(b.account.ID)
	mustE2E(t, err)
	mustE2E(t, e.redis.PExpire(e.ctx, key, time.Hour).Err())
	beforeB := readBasketRedis(t, e, b.account.ID)
	for _, req := range []basketRequest{
		{"POST", basketPath + "/items", `{"product_id":"` + d.x.String() + `","quantity":1,"account_id":"` + a.account.ID.String() + `"}`},
		{"GET", basketPath + "?account_id=" + a.account.ID.String(), ""},
	} {
		expectHTTP(t, basketCall(t, e, b, req, vb.expected()), 400, "invalid_request")
	}
	pathReq := basketRequest{"GET", basketPath + "/" + a.account.ID.String(), ""}
	wrongPath, err := http.NewRequestWithContext(e.ctx, pathReq.method, e.server.URL+"/api/v1"+pathReq.path, nil)
	mustE2E(t, err)
	wrongResponse, err := b.client.Do(wrongPath)
	mustE2E(t, err)
	mustE2E(t, wrongResponse.Body.Close())
	if wrongResponse.StatusCode != 404 {
		t.Fatalf("unexpected owner path status %d", wrongResponse.StatusCode)
	}
	in := basketInput(getBasket(), b, "")
	in.headers.Set("X-Account-ID", a.account.ID.String())
	got := basketOK(t, e.request(t, b.client, "GET", basketPath, in))
	assertBasketView(t, e, b, got, kopecks(600), nil, map[uuid.UUID]int{d.y: 2})
	expectHTTP(t, basketCall(t, e, b, addBasketItem(d.x, 1), va.expected()), 409, "basket_revision_conflict")
	va = basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), va.expected()))
	_ = basketOK(t, basketCall(t, e, a, clearBasket(), va.expected()))
	assertBasketUnchanged(t, beforeB, readBasketRedis(t, e, b.account.ID))
	va = basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), "empty"))

	e.clearCooldown(t, a.email)
	second := basketLogin(t, e, a.email, "/auth/login")
	got = basketOK(t, basketCall(t, e, second, getBasket(), ""))
	if got.expected() != va.expected() {
		t.Fatal("second session did not see Basket")
	}
	va = basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), va.expected()))
	expectHTTP(t, basketCall(t, e, second, addBasketItem(d.x, 1), got.expected()), 409, "basket_revision_conflict")
	expectHTTP(t, e.request(t, a.client, "POST", "/auth/logout", e2eRequest{origin: allowedOrigin, csrf: a.csrf}), 204, "")
	expectHTTP(t, basketCall(t, e, a, getBasket(), ""), 401, "unauthorized")
	got = basketOK(t, basketCall(t, e, second, getBasket(), ""))
	if got.expected() != va.expected() {
		t.Fatal("logout changed Basket")
	}

	e.clearCooldown(t, a.email)
	id, code := e.challenge(t, second.client, "/accounts/me/delete", a.email, second.csrf)
	before := readBasketRedis(t, e, a.account.ID)
	expectHTTP(t, e.request(t, second.client, "DELETE", "/accounts/me", e2eRequest{
		origin: allowedOrigin, csrf: second.csrf, body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code},
	}), 204, "")
	expectHTTP(t, basketCall(t, e, second, getBasket(), ""), 401, "unauthorized")
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
	e.clearCooldown(t, a.email)
	restored := basketLogin(t, e, a.email, "/accounts/restore")
	if restored.account.ID != a.account.ID {
		t.Fatal("restore changed account ID")
	}
	restoredView := basketOK(t, basketCall(t, e, restored, getBasket(), ""))
	assertBasketView(t, e, restored, restoredView, kopecks(200), nil, map[uuid.UUID]int{d.x: 2})
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))

	// Exercise privacy cleanup and order handoff directly, without exposing routes.
	snap, err := e.basket.GetSnapshot(e.ctx, restored.account.ID, *restoredView.Revision)
	mustE2E(t, err)
	snap.Items[0].Quantity = 99
	newView := basketOK(t, basketCall(t, e, restored, addBasketItem(d.x, 1), restoredView.expected()))
	if newView.Quantity != 3 {
		t.Fatal("snapshot modified stored quantities")
	}
	_, err = e.basket.GetSnapshot(e.ctx, restored.account.ID, snap.Revision)
	assertBasketError(t, err, basketdomain.ErrRevisionConflict)
	after := readBasketRedis(t, e, restored.account.ID)
	outcome, err := e.basket.ClearIfRevision(e.ctx, restored.account.ID, snap.Revision)
	mustE2E(t, err)
	if outcome != basketdomain.RevisionMismatch {
		t.Fatal(outcome)
	}
	assertBasketUnchanged(t, after, readBasketRedis(t, e, restored.account.ID))
	outcome, err = e.basket.ClearIfRevision(e.ctx, restored.account.ID, *newView.Revision)
	mustE2E(t, err)
	if outcome != basketdomain.Cleared {
		t.Fatal(outcome)
	}
	outcome, err = e.basket.ClearIfRevision(e.ctx, restored.account.ID, *newView.Revision)
	mustE2E(t, err)
	if outcome != basketdomain.AlreadyEmpty {
		t.Fatal(outcome)
	}
	_, err = e.basket.GetSnapshot(e.ctx, restored.account.ID, *newView.Revision)
	assertBasketError(t, err, basket.ErrEmptyBasket)
	_ = basketOK(t, basketCall(t, e, restored, addBasketItem(d.x, 1), "empty"))
	oldBasket := readBasketRedis(t, e, restored.account.ID)
	// Backdate only this disposable account to exercise the real post-grace
	// anonymizer without waiting seven days or wiring Basket cleanup into it.
	_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET deleted_at=now()-interval '8 days' WHERE id=$1", restored.account.ID)
	mustE2E(t, err)
	anonymized, err := anonymizer.AnonymizeAccount(e.ctx, restored.account.ID, time.Now())
	mustE2E(t, err)
	if !anonymized {
		t.Fatal("fixture account was not anonymized")
	}
	e.clearCooldown(t, a.email)
	recreated := basketLogin(t, e, a.email, "/auth/register")
	if recreated.account.ID == restored.account.ID {
		t.Fatal("re-registration reused the anonymized account ID")
	}
	assertBasketView(t, e, recreated, basketOK(t, basketCall(t, e, recreated, getBasket(), "")), kopecks(0), []string{"empty_basket"}, nil)
	assertBasketUnchanged(t, oldBasket, readBasketRedis(t, e, restored.account.ID))
	mustE2E(t, e.basket.DeleteAnonymizedAccountBasket(e.ctx, restored.account.ID))
	mustE2E(t, e.basket.DeleteAnonymizedAccountBasket(e.ctx, restored.account.ID))
	oldKey, err := basketrepo.BasketKey(restored.account.ID)
	mustE2E(t, err)
	exists, err := e.redis.Exists(e.ctx, oldKey).Result()
	mustE2E(t, err)
	if exists != 0 {
		t.Fatal("internal cleanup left the anonymized account key")
	}
	assertBasketUnchanged(t, beforeB, readBasketRedis(t, e, b.account.ID))
}

func testBasketGuards(t *testing.T, e *e2eAPI, d basketCatalogData) {
	a, b := basketRegister(t, e), basketRegister(t, e)
	current := basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), "empty"))
	before := readBasketRedis(t, e, a.account.ID)
	pair, err := e.jwt.IssueTokenPair(a.account.ID, a.id, "customer", time.Now().Add(-time.Hour))
	mustE2E(t, err)
	raw := e.client(t, false)
	sessionKey := "auth:session:" + a.id.String()
	// Preserve the real session while exercising a revoked-session schedule.
	revokedKey := sessionKey + ":basket-fixture"
	for _, req := range []basketRequest{getBasket(), addBasketItem(d.x, 1), setBasketItem(d.x, 2), removeBasketItem(d.x), clearBasket()} {
		check := func(t *testing.T, client *http.Client, in e2eRequest, status int, code string) {
			t.Helper()
			expectHTTP(t, e.request(t, client, req.method, req.path, in), status, code)
			assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
		}
		in := basketInput(req, a, current.expected())
		check(t, raw, in, 401, "unauthorized")
		for _, token := range []string{"bad-token", string(pair.AccessToken)} {
			in.cookies = []*http.Cookie{{Name: cookies.AccessCookieName, Value: token}}
			check(t, raw, in, 401, "unauthorized")
		}
		in.cookies = nil
		t.Run(req.method+"/"+req.path+"/revoked", func(t *testing.T) {
			mustE2E(t, e.redis.Rename(e.ctx, sessionKey, revokedKey).Err())
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := e.redis.Rename(ctx, revokedKey, sessionKey).Err(); err != nil {
					t.Errorf("restore session fixture: %v", err)
				}
			})
			check(t, a.client, in, 401, "unauthorized")
		})
		for _, change := range []struct {
			set, reset, code string
			status           int
		}{
			{"status='blocked'", "status='active'", "account_forbidden", 403},
			{"deleted_at=now()", "deleted_at=NULL", "unauthorized", 401},
		} {
			t.Run(req.method+"/"+req.path+"/"+change.set, func(t *testing.T) {
				_, err := e.pool.Exec(e.ctx, "UPDATE auth.accounts SET "+change.set+" WHERE id=$1", a.account.ID)
				mustE2E(t, err)
				t.Cleanup(func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					if _, err := e.pool.Exec(ctx, "UPDATE auth.accounts SET "+change.reset+" WHERE id=$1", a.account.ID); err != nil {
						t.Errorf("restore account fixture: %v", err)
					}
				})
				check(t, a.client, in, change.status, change.code)
			})
		}
		if req.method == "GET" {
			check(t, a.client, in, 200, "")
			continue
		}
		for _, csrf := range []string{"", "bad", b.csrf} {
			in.csrf = csrf
			check(t, a.client, in, 403, "csrf_invalid")
		}
		in.csrf = a.csrf
		for _, origin := range []string{"", "null", "https://untrusted.example"} {
			in.origin = origin
			check(t, a.client, in, 403, "origin_not_allowed")
		}
		in.origin = ""
		in.headers.Set("Referer", allowedOrigin+"/cart")
		after := basketOK(t, e.request(t, a.client, req.method, req.path, in))
		// Restore the starting quantity for the next route via normal requests.
		if after.Revision == nil {
			after = basketOK(t, basketCall(t, e, a, addBasketItem(d.x, 1), "empty"))
		} else {
			after = basketOK(t, basketCall(t, e, a, setBasketItem(d.x, 1), after.expected()))
		}
		current = after
		before = readBasketRedis(t, e, a.account.ID)
	}
}

func testBasketLimits(t *testing.T, e *e2eAPI, d basketCatalogData) {
	b := basketRegister(t, e)
	view := basketOK(t, basketCall(t, e, b, addBasketItem(d.x, 1), "empty"))
	view = basketOK(t, basketCall(t, e, b, addBasketItem(d.x, 98), view.expected()))
	assertBasketView(t, e, b, view, kopecks(9900), nil, map[uuid.UUID]int{d.x: 99})
	before := readBasketRedis(t, e, b.account.ID)
	expectHTTP(t, basketCall(t, e, b, addBasketItem(d.x, 1), view.expected()), 409, "basket_quantity_limit_exceeded")
	for _, qty := range []string{"100", "0", "-1", "1.5", `"2"`} {
		req := basketRequest{"PATCH", basketPath + "/items/" + d.x.String(), `{"quantity":` + qty + `}`}
		expectHTTP(t, basketCall(t, e, b, req, view.expected()), 400, "invalid_quantity")
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	}
	_ = basketOK(t, basketCall(t, e, b, setBasketItem(d.x, 99), view.expected()))
	assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))

	// Seed only Catalog rows in bulk; all 50 Basket entries go through HTTP CAS.
	rows, err := e.pool.Query(e.ctx, `
	  WITH p AS (INSERT INTO catalog.products(title,price,unit,is_active)
	    SELECT 'Basket limit '||n,1,'piece',true FROM generate_series(1,51) n RETURNING id),
	  memberships AS (INSERT INTO catalog.product_categories(product_id,category_id) SELECT id,$1 FROM p),
	  images AS (INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$2 FROM p)
	  SELECT id FROM p ORDER BY id`, d.leaf, d.image)
	mustE2E(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	mustE2E(t, err)
	if len(ids) != 51 {
		t.Fatal("wrong Catalog fixture size")
	}
	view = basketOK(t, basketCall(t, e, b, clearBasket(), view.expected()))
	quantities := make(map[uuid.UUID]int, 50)
	for i, id := range ids[:50] {
		quantity := 99
		if i == 0 {
			quantity = 98
		}
		view = basketOK(t, basketCall(t, e, b, addBasketItem(id, quantity), view.expected()))
		quantities[id] = quantity
	}
	before = readBasketRedis(t, e, b.account.ID)
	expectHTTP(t, basketCall(t, e, b, addBasketItem(ids[50], 1), view.expected()), 409, "basket_product_limit_exceeded")
	assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	view = basketOK(t, basketCall(t, e, b, addBasketItem(ids[0], 1), view.expected()))
	quantities[ids[0]] = 99
	assertBasketView(t, e, b, view, kopecks(4950), nil, quantities)
	view = basketOK(t, basketCall(t, e, b, removeBasketItem(ids[0]), view.expected()))
	view = basketOK(t, basketCall(t, e, b, addBasketItem(ids[50], 99), view.expected()))
	delete(quantities, ids[0])
	quantities[ids[50]] = 99
	assertBasketView(t, e, b, view, kopecks(4950), nil, quantities)
}

func testBasketCatalogHTTP(t *testing.T, e *e2eAPI, d basketCatalogData) {
	a := basketRegister(t, e)
	d.root = d.admin.newCategory(t, "Basket parity root", nil).ID
	d.leaf = d.admin.newCategory(t, "Basket parity leaf", &d.root).ID
	hiddenRoot := d.admin.newCategory(t, "Basket hidden root", nil).ID
	hiddenLeaf := d.admin.newCategory(t, "Basket hidden leaf", &hiddenRoot).ID
	inactive := d.admin.newCategory(t, "Basket inactive", nil).ID
	inactiveProduct := d.product(t, "piece", 40, []uuid.UUID{d.leaf}, []uuid.UUID{d.image}, false)
	hiddenByCategory := d.product(t, "piece", 40, []uuid.UUID{inactive}, []uuid.UUID{d.image}, true)
	hiddenByAncestor := d.product(t, "piece", 40, []uuid.UUID{hiddenLeaf}, []uuid.UUID{d.image}, true)
	mixed := d.product(t, "piece", 40, []uuid.UUID{hiddenLeaf, d.leaf}, []uuid.UUID{d.image}, true)
	expectHTTP(t, d.admin.change(t, "PATCH", "/categories/"+hiddenRoot.String(), map[string]bool{"is_active": false}), 200, "")
	expectHTTP(t, d.admin.change(t, "PATCH", "/categories/"+inactive.String(), map[string]bool{"is_active": false}), 200, "")
	missingImage := d.product(t, "piece", 40, []uuid.UUID{d.leaf}, nil, false)
	_, err := e.pool.Exec(e.ctx, "UPDATE catalog.products SET is_active=true WHERE id=$1", missingImage)
	mustE2E(t, err)
	for _, id := range []uuid.UUID{inactiveProduct, uuid.New(), hiddenByCategory, hiddenByAncestor, missingImage} {
		expectHTTP(t, d.admin.readPublic(t, "/products/"+id.String()), 404, "not_found")
		expectHTTP(t, basketCall(t, e, a, addBasketItem(id, 1), "empty"), 409, "product_unavailable")
		assertBasketView(t, e, a, basketOK(t, basketCall(t, e, a, getBasket(), "")), kopecks(0), []string{"empty_basket"}, nil)
	}
	expectHTTP(t, d.admin.readPublic(t, "/products/"+mixed.String()), 200, "")
	view := basketOK(t, basketCall(t, e, a, addBasketItem(mixed, 2), "empty"))
	key, err := basketrepo.BasketKey(a.account.ID)
	mustE2E(t, err)
	mustE2E(t, e.redis.PExpire(e.ctx, key, time.Hour).Err())
	before := readBasketRedis(t, e, a.account.ID)
	newImage := d.admin.upload(t, catalogPNG(t)).ID
	d.admin.patch(t, mixed, map[string]any{"title": "Basket renamed", "unit": "set", "price": 71, "image_ids": []uuid.UUID{newImage, d.image}})
	changed := basketOK(t, basketCall(t, e, a, getBasket(), ""))
	assertBasketView(t, e, a, changed, kopecks(142), nil, map[uuid.UUID]int{mixed: 2})
	item := changed.Items[0]
	if item.Title == nil || *item.Title != "Basket renamed" || item.Unit == nil || *item.Unit != "set" ||
		item.UnitPrice == nil || *item.UnitPrice != 71 || item.TotalPrice == nil || *item.TotalPrice != 142 ||
		item.ImageID == nil || *item.ImageID != newImage || changed.expected() != view.expected() {
		t.Fatalf("stale projection: %+v", item)
	}
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
	// A historical padded title still satisfies the shared public predicate.
	title := strings.Repeat("🎂", 200)
	rawTitle := strings.Repeat(" ", 100) + title + strings.Repeat(" ", 100)
	_, err = e.pool.Exec(e.ctx, "UPDATE catalog.products SET title=$1 WHERE id=$2", rawTitle, mixed)
	mustE2E(t, err)
	public := catalogDecode[catalogProduct](t, d.admin.readPublic(t, "/products/"+mixed.String()), 200)
	if public.Title != rawTitle {
		t.Fatal("public projection no longer returns the stored title")
	}
	reply := basketCall(t, e, a, getBasket(), "")
	normalized := basketOK(t, reply)
	assertBasketView(t, e, a, normalized, kopecks(142), nil, map[uuid.UUID]int{mixed: 2})
	if len(title) != 800 || len(reply.body) >= 2048 || normalized.Items[0].Title == nil || *normalized.Items[0].Title != title {
		t.Fatal("Basket did not return the normalized 200-rune title within the byte budget")
	}
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
	hide := func() basketHTTPView {
		t.Helper()
		expectHTTP(t, d.admin.readPublic(t, "/products/"+mixed.String()), 404, "not_found")
		current := basketOK(t, basketCall(t, e, a, getBasket(), ""))
		assertBasketView(t, e, a, current, nil, []string{"unavailable_items"}, map[uuid.UUID]int{mixed: view.Quantity})
		i := current.Items[0]
		if i.Available || i.Title != nil || i.Unit != nil || i.UnitPrice != nil || i.TotalPrice != nil || i.ImageID != nil ||
			current.expected() != view.expected() {
			t.Fatalf("hidden projection: %+v", i)
		}
		return current
	}
	d.admin.patch(t, mixed, map[string]bool{"is_active": false})
	_ = hide()
	expectHTTP(t, basketCall(t, e, a, addBasketItem(mixed, 1), view.expected()), 409, "product_unavailable")
	expectHTTP(t, basketCall(t, e, a, setBasketItem(mixed, 3), view.expected()), 409, "product_unavailable")
	_ = basketOK(t, basketCall(t, e, a, setBasketItem(mixed, 2), view.expected()))
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
	view = basketOK(t, basketCall(t, e, a, setBasketItem(mixed, 1), view.expected()))
	_ = hide()
	d.admin.patch(t, mixed, map[string]bool{"is_active": true})
	assertBasketView(t, e, a, basketOK(t, basketCall(t, e, a, getBasket(), "")), kopecks(71), nil, map[uuid.UUID]int{mixed: 1})
	expectHTTP(t, d.admin.change(t, "PATCH", "/categories/"+d.root.String(), map[string]bool{"is_active": false}), 200, "")
	before = readBasketRedis(t, e, a.account.ID)
	_ = hide()
	assertBasketUnchanged(t, before, readBasketRedis(t, e, a.account.ID))
	_ = basketOK(t, basketCall(t, e, a, removeBasketItem(mixed), view.expected()))
	expectHTTP(t, d.admin.change(t, "PATCH", "/categories/"+d.root.String(), map[string]bool{"is_active": true}), 200, "")
	view = basketOK(t, basketCall(t, e, a, addBasketItem(mixed, 1), "empty"))
	d.admin.patch(t, mixed, map[string]bool{"is_active": false})
	_ = basketOK(t, basketCall(t, e, a, clearBasket(), view.expected()))
}

func testBasketMoney(t *testing.T, e *e2eAPI, d basketCatalogData) {
	a := basketRegister(t, e)
	const maxPrice int64 = 9007199254740991
	x := d.product(t, "piece", maxPrice, []uuid.UUID{d.leaf}, []uuid.UUID{d.image}, true)
	y := d.product(t, "piece", 1, []uuid.UUID{d.leaf}, []uuid.UUID{d.image}, true)
	view := basketOK(t, basketCall(t, e, a, addBasketItem(x, 1), "empty"))
	assertBasketView(t, e, a, view, kopecks(maxPrice), nil, map[uuid.UUID]int{x: 1})
	view = basketOK(t, basketCall(t, e, a, addBasketItem(y, 1), view.expected()))
	assertBasketView(t, e, a, view, nil, []string{"amount_overflow"}, map[uuid.UUID]int{x: 1, y: 1})
	for _, item := range view.Items {
		if item.TotalPrice == nil {
			t.Fatal("subtotal overflow lost valid line total")
		}
	}
	view = basketOK(t, basketCall(t, e, a, setBasketItem(x, 99), view.expected()))
	for _, item := range view.Items {
		if item.ProductID == x && (item.TotalPrice != nil || item.UnitPrice == nil || *item.UnitPrice != maxPrice) {
			t.Fatal("invalid line overflow projection")
		}
	}
	d.admin.patch(t, y, map[string]bool{"is_active": false})
	view = basketOK(t, basketCall(t, e, a, getBasket(), ""))
	assertBasketView(t, e, a, view, nil, []string{"unavailable_items", "amount_overflow"}, map[uuid.UUID]int{x: 99, y: 1})
	view = basketOK(t, basketCall(t, e, a, setBasketItem(x, 1), view.expected()))
	view = basketOK(t, basketCall(t, e, a, removeBasketItem(y), view.expected()))
	assertBasketView(t, e, a, view, kopecks(maxPrice), nil, map[uuid.UUID]int{x: 1})
	_ = basketOK(t, basketCall(t, e, a, clearBasket(), view.expected()))
}

func testBasketCorruption(t *testing.T, e *e2eAPI, d basketCatalogData) {
	b := basketRegister(t, e)
	key, err := basketrepo.BasketKey(b.account.ID)
	mustE2E(t, err)
	rev := uuid.NewString()
	valid := map[string]string{"_revision": rev, d.x.String(): "1"}
	many := map[string]string{"_revision": rev}
	for range basketdomain.MaxProducts + 1 {
		many[uuid.NewString()] = "1"
	}
	for _, tc := range []struct {
		name   string
		fields map[string]string
	}{
		{"wrong type", nil}, {"missing revision", map[string]string{d.x.String(): "1"}},
		{"invalid revision", map[string]string{"_revision": "bad", d.x.String(): "1"}},
		{"bad product", map[string]string{"_revision": rev, "bad": "1"}},
		{"bad quantity", map[string]string{"_revision": rev, d.x.String(): "bad"}},
		{"above limit", map[string]string{"_revision": rev, d.x.String(): "100"}},
		{"oversized revision", map[string]string{"_revision": strings.Repeat("a", 256), d.x.String(): "1"}},
		{"oversized product field", map[string]string{"_revision": rev, strings.Repeat("a", 256): "1"}},
		{"oversized quantity", map[string]string{"_revision": rev, d.x.String(): strings.Repeat("9", 256)}},
		{"too many", many}, {"missing TTL", valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustE2E(t, e.redis.Del(e.ctx, key).Err())
			if tc.fields == nil {
				mustE2E(t, e.redis.Set(e.ctx, key, "sensitive-fixture", time.Hour).Err())
			} else {
				mustE2E(t, e.redis.HSet(e.ctx, key, tc.fields).Err())
				if tc.name != "missing TTL" {
					mustE2E(t, e.redis.PExpire(e.ctx, key, time.Hour).Err())
				}
			}
			before, err := e.redis.Dump(e.ctx, key).Result()
			mustE2E(t, err)
			expiry, err := e.redis.PExpireTime(e.ctx, key).Result()
			mustE2E(t, err)
			for _, req := range []basketRequest{getBasket(), addBasketItem(d.x, 1), clearBasket()} {
				res := basketCall(t, e, b, req, rev)
				expectHTTP(t, res, 500, "basket_corrupted")
				if strings.Contains(string(res.body), key) || strings.Contains(string(res.body), "sensitive-fixture") || strings.Contains(string(res.body), strings.Repeat("a", 256)) || strings.Contains(string(res.body), strings.Repeat("9", 256)) {
					t.Fatal("internal Redis state leaked")
				}
			}
			after, err := e.redis.Dump(e.ctx, key).Result()
			mustE2E(t, err)
			newExpiry, err := e.redis.PExpireTime(e.ctx, key).Result()
			mustE2E(t, err)
			if after != before || newExpiry != expiry {
				t.Fatal("corruption was changed")
			}
		})
	}
}
