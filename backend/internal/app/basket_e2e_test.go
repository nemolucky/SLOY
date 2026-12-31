package app

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	basketrepo "github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
)

const basketPath = "/basket"

type basketHTTPView struct {
	Revision *uuid.UUID `json:"revision"`
	Items    []struct {
		ProductID  uuid.UUID  `json:"product_id"`
		Quantity   int        `json:"quantity"`
		Available  bool       `json:"is_available"`
		Title      *string    `json:"title"`
		Unit       *string    `json:"unit"`
		UnitPrice  *int64     `json:"unit_price"`
		TotalPrice *int64     `json:"total_price"`
		ImageID    *uuid.UUID `json:"image_id"`
	} `json:"items"`
	Quantity    int      `json:"total_quantity"`
	Subtotal    *int64   `json:"subtotal_price"`
	CanCheckout bool     `json:"can_checkout"`
	Blockers    []string `json:"checkout_blockers"`
}

type basketBrowser struct {
	client *http.Client
	e2eSession
	email string
}

func basketLogin(t *testing.T, e *e2eAPI, email, route string) basketBrowser {
	t.Helper()
	c := e.client(t, true)
	id, code := e.challenge(t, c, route, email, "")
	return basketBrowser{c, e.verify(t, c, id, code), email}
}

func basketRegister(t *testing.T, e *e2eAPI) basketBrowser {
	t.Helper()
	b := basketLogin(t, e, uuid.NewString()+"@basket.example.test", "/auth/register")
	u, err := url.Parse(e.server.URL + "/api/v1/basket")
	mustE2E(t, err)
	if got := b.client.Jar.Cookies(u); len(got) != 1 || got[0].Name != cookies.AccessCookieName {
		t.Fatalf("Basket cookie paths sent %v cookies, expected only access cookie", len(got))
	}
	return b
}

type basketRequest struct{ method, path, body string }

func addBasketItem(id uuid.UUID, quantity int) basketRequest {
	return basketRequest{"POST", basketPath + "/items", fmt.Sprintf(`{"product_id":%q,"quantity":%d}`, id, quantity)}
}
func setBasketItem(id uuid.UUID, quantity int) basketRequest {
	return basketRequest{"PATCH", basketPath + "/items/" + id.String(), fmt.Sprintf(`{"quantity":%d}`, quantity)}
}
func removeBasketItem(id uuid.UUID) basketRequest {
	return basketRequest{"DELETE", basketPath + "/items/" + id.String(), ""}
}
func clearBasket() basketRequest { return basketRequest{"DELETE", basketPath, ""} }
func getBasket() basketRequest   { return basketRequest{"GET", basketPath, ""} }

func basketInput(req basketRequest, b basketBrowser, revision string) e2eRequest {
	in := e2eRequest{headers: make(http.Header)}
	if req.body != "" {
		in.raw = []byte(req.body)
	}
	if req.method != "GET" {
		in.origin, in.csrf = allowedOrigin, b.csrf
		if revision != "" {
			in.headers.Set("X-Basket-Revision", revision)
		}
	}
	return in
}

func basketCall(t *testing.T, e *e2eAPI, b basketBrowser, req basketRequest, revision string) e2eResponse {
	t.Helper()
	return e.request(t, b.client, req.method, req.path, basketInput(req, b, revision))
}
func basketOK(t *testing.T, response e2eResponse) basketHTTPView {
	t.Helper()
	view := catalogDecode[basketHTTPView](t, response, 200)
	if view.Items == nil || view.Blockers == nil {
		t.Fatalf("null array: %s", response.body)
	}
	return view
}
func (view basketHTTPView) expected() string {
	if view.Revision == nil {
		return "empty"
	}
	return view.Revision.String()
}

type basketRedisState struct {
	fields  map[string]string
	expires time.Duration
}

func readBasketRedis(t *testing.T, e *e2eAPI, owner uuid.UUID) basketRedisState {
	t.Helper()
	key, err := basketrepo.BasketKey(owner)
	mustE2E(t, err)
	fields, err := e.redis.HGetAll(e.ctx, key).Result()
	mustE2E(t, err)
	expiry, err := e.redis.PExpireTime(e.ctx, key).Result()
	mustE2E(t, err)
	return basketRedisState{fields, expiry}
}
func assertBasketUnchanged(t *testing.T, before, after basketRedisState) {
	t.Helper()
	if !maps.Equal(before.fields, after.fields) || before.expires != after.expires {
		t.Fatalf("Basket changed: before=%v after=%v", before, after)
	}
}
func assertBasketView(t *testing.T, e *e2eAPI, b basketBrowser, view basketHTTPView, subtotal *int64, blockers []string, quantities map[uuid.UUID]int) {
	t.Helper()
	quantity := 0
	fields := make(map[string]string, len(quantities)+1)
	for id, qty := range quantities {
		quantity += qty
		fields[id.String()] = strconv.Itoa(qty)
	}
	if len(view.Items) != len(quantities) || view.Quantity != quantity || !reflect.DeepEqual(view.Subtotal, subtotal) ||
		!slices.Equal(view.Blockers, blockers) || view.CanCheckout != (len(blockers) == 0) {
		t.Fatalf("wrong Basket DTO: %+v, want quantities %v blockers %v", view, quantities, blockers)
	}
	for i, item := range view.Items {
		if item.Quantity != quantities[item.ProductID] || (i > 0 && view.Items[i-1].ProductID.String() >= item.ProductID.String()) {
			t.Fatalf("wrong item quantity or order: %+v", view.Items)
		}
	}
	if len(quantities) > 0 {
		if view.Revision == nil || *view.Revision == uuid.Nil {
			t.Fatal("nonempty Basket is missing its revision")
		}
		fields["_revision"] = view.Revision.String()
	} else if view.Revision != nil {
		t.Fatal("empty Basket had a revision")
	}
	state := readBasketRedis(t, e, b.account.ID)
	if !maps.Equal(state.fields, fields) {
		t.Fatalf("Redis hash=%v want=%v", state.fields, fields)
	}
	if (state.expires > time.Duration(time.Now().UnixMilli())*time.Millisecond) != (len(quantities) > 0) {
		t.Fatalf("wrong key/expiration state: %v", state)
	}
}
func kopecks(v int64) *int64 { return &v }

type basketCatalogData struct {
	admin                   catalogHTTPFixture
	root, leaf, image, x, y uuid.UUID
}

func newBasketCatalogData(t *testing.T, e *e2eAPI) basketCatalogData {
	t.Helper()
	f := newCatalogHTTPFixture(t, e)
	root := f.newCategory(t, f.prefix+" Basket root", nil).ID
	leaf := f.newCategory(t, f.prefix+" Basket leaf", &root).ID
	image := f.upload(t, catalogPNG(t)).ID
	d := basketCatalogData{admin: f, root: root, leaf: leaf, image: image}
	d.x = d.product(t, "piece", 100, []uuid.UUID{leaf}, []uuid.UUID{image}, true)
	d.y = d.product(t, "set", 300, []uuid.UUID{leaf}, []uuid.UUID{image}, true)
	return d
}
func (d basketCatalogData) product(t *testing.T, unit string, price int64, categories, images []uuid.UUID, active bool) uuid.UUID {
	t.Helper()
	body := map[string]any{"title": "Basket " + uuid.NewString(), "price": price, "unit": unit}
	if categories != nil {
		body["category_ids"] = categories
	}
	if images != nil {
		body["image_ids"] = images
	}
	got := catalogDecode[catalogProduct](t, d.admin.change(t, "POST", "/products", body), 201)
	if active {
		d.admin.patch(t, got.ID, map[string]bool{"is_active": true})
	}
	return got.ID
}

func TestBasketHTTPE2E(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable PostgreSQL, Redis, S3 and TLS HTTP")
	}
	e, anonymizer := newE2EAPI(t)
	d := newBasketCatalogData(t, e)
	t.Run("lifecycle and TTL", func(t *testing.T) { testBasketLifecycle(t, e, d) })
	t.Run("revision conflicts", func(t *testing.T) { testBasketConflicts(t, e, d) })
	t.Run("concurrent mutations", func(t *testing.T) { testBasketConcurrent(t, e, d) })
	t.Run("isolation sessions and restore", func(t *testing.T) { testBasketAccounts(t, e, d, anonymizer) })
	t.Run("authentication CSRF and Origin", func(t *testing.T) { testBasketGuards(t, e, d) })
	t.Run("quantity and distinct limits", func(t *testing.T) { testBasketLimits(t, e, d) })
	t.Run("Catalog parity and updates", func(t *testing.T) { testBasketCatalogHTTP(t, e, d) })
	t.Run("money boundaries", func(t *testing.T) { testBasketMoney(t, e, d) })
	t.Run("corrupted hashes", func(t *testing.T) { testBasketCorruption(t, e, d) })
}

func testBasketLifecycle(t *testing.T, e *e2eAPI, d basketCatalogData) {
	b := basketRegister(t, e)
	key, err := basketrepo.BasketKey(b.account.ID)
	mustE2E(t, err)
	view := basketHTTPView{}
	step := func(req basketRequest, total int64, quantities map[uuid.UUID]int, changed bool) {
		t.Helper()
		before := readBasketRedis(t, e, b.account.ID)
		prev := view.expected()
		view = basketOK(t, basketCall(t, e, b, req, prev))
		var blockers []string
		if len(quantities) == 0 {
			blockers = []string{"empty_basket"}
		}
		assertBasketView(t, e, b, view, &total, blockers, quantities)
		if changed == (prev == view.expected()) {
			t.Fatalf("incorrect revision after %+v", req)
		}
		if !changed {
			assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
		} else if len(quantities) > 0 {
			ttl, err := e.redis.PTTL(e.ctx, key).Result()
			mustE2E(t, err)
			if ttl > basketrepo.BasketTTL || ttl < basketrepo.BasketTTL-time.Minute {
				t.Fatalf("TTL %v", ttl)
			}
			mustE2E(t, e.redis.PExpire(e.ctx, key, time.Hour).Err())
		}
	}
	step(getBasket(), 0, nil, false)
	step(clearBasket(), 0, nil, false)
	step(removeBasketItem(d.x), 0, nil, false)
	step(addBasketItem(d.x, 1), 100, map[uuid.UUID]int{d.x: 1}, true)
	step(addBasketItem(d.y, 1), 400, map[uuid.UUID]int{d.x: 1, d.y: 1}, true)
	step(addBasketItem(d.x, 2), 600, map[uuid.UUID]int{d.x: 3, d.y: 1}, true)
	step(setBasketItem(d.x, 2), 500, map[uuid.UUID]int{d.x: 2, d.y: 1}, true)
	step(setBasketItem(d.x, 2), 500, map[uuid.UUID]int{d.x: 2, d.y: 1}, false)
	step(removeBasketItem(uuid.New()), 500, map[uuid.UUID]int{d.x: 2, d.y: 1}, false)
	step(removeBasketItem(d.x), 300, map[uuid.UUID]int{d.y: 1}, true)
	step(removeBasketItem(d.y), 0, nil, true)
	step(getBasket(), 0, nil, false)
	step(addBasketItem(d.x, 1), 100, map[uuid.UUID]int{d.x: 1}, true)
	cleared := view.expected()
	step(clearBasket(), 0, nil, true)
	step(getBasket(), 0, nil, false)
	step(addBasketItem(d.x, 1), 100, map[uuid.UUID]int{d.x: 1}, true)
	expiredRevision := view.expected()
	if cleared == expiredRevision {
		t.Fatal("explicit Add after Clear reused revision")
	}
	mustE2E(t, e.redis.PExpireAt(e.ctx, key, time.Now().Add(-time.Second)).Err())
	view = basketOK(t, basketCall(t, e, b, getBasket(), ""))
	assertBasketView(t, e, b, view, kopecks(0), []string{"empty_basket"}, nil)
	step(addBasketItem(d.x, 1), 100, map[uuid.UUID]int{d.x: 1}, true)
	if view.expected() == expiredRevision {
		t.Fatal("recreated Basket reused expired revision")
	}
}

func testBasketConflicts(t *testing.T, e *e2eAPI, d basketCatalogData) {
	b := basketRegister(t, e)
	add := addBasketItem(d.x, 1)
	empty := readBasketRedis(t, e, b.account.ID)
	expectHTTP(t, basketCall(t, e, b, add, uuid.NewString()), 409, "basket_revision_conflict")
	assertBasketUnchanged(t, empty, readBasketRedis(t, e, b.account.ID))
	view := basketOK(t, basketCall(t, e, b, add, "empty"))
	stale := view.expected()
	view = basketOK(t, basketCall(t, e, b, add, stale))
	before := readBasketRedis(t, e, b.account.ID)
	for _, req := range []basketRequest{add, setBasketItem(d.x, 3), setBasketItem(d.x, 2), removeBasketItem(d.x), removeBasketItem(uuid.New()), clearBasket()} {
		expectHTTP(t, basketCall(t, e, b, req, stale), 409, "basket_revision_conflict")
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	}
	expectHTTP(t, basketCall(t, e, b, add, "empty"), 409, "basket_revision_conflict")
	assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	assertBasketView(t, e, b, view, kopecks(200), nil, map[uuid.UUID]int{d.x: 2})
}
