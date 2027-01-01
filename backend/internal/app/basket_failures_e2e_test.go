package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	basketrepo "github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/redis/go-redis/v9"
)

type basketProcessHook struct {
	process func(context.Context, redis.Cmder, redis.ProcessHook) error
}

func (basketProcessHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (basketProcessHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h basketProcessHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error { return h.process(ctx, cmd, next) }
}

func TestBasketHTTPFaultE2E(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable PostgreSQL, Redis, S3 and TLS HTTP")
	}
	e, _ := newE2EAPI(t)
	d := newBasketCatalogData(t, e)
	t.Run("Redis response loss", func(t *testing.T) {
		b := basketRegister(t, e)
		_ = basketOK(t, basketCall(t, e, b, getBasket(), "")) // Warm EVALSHA via the read-only script.
		key, err := basketrepo.BasketKey(b.account.ID)
		mustE2E(t, err)
		drop := testutil.NewRedisReplyDrop("evalsha", func() error {
			fields, err := e.redis.HGetAll(e.ctx, key).Result()
			if err != nil {
				return err
			}
			if fields[d.x.String()] != "1" || fields["_revision"] == "" {
				return fmt.Errorf("Redis reply dropped before observed write: %v", fields)
			}
			return nil
		})
		e.basketWrite.AddHook(drop)
		res := basketCall(t, e, b, addBasketItem(d.x, 1), "empty")
		expectHTTP(t, res, 503, "basket_mutation_outcome_unknown")
		assertNoBasketDetails(t, res, key)
		select {
		case err := <-drop.Observed():
			mustE2E(t, err)
		default:
			t.Fatal("fault injection did not observe the write")
		}
		if sha, eval := drop.Attempts(); sha != 1 || eval != 0 {
			t.Fatalf("mutating script attempts: EVALSHA=%d EVAL=%d", sha, eval)
		}
		view := basketOK(t, basketCall(t, e, b, getBasket(), ""))
		assertBasketView(t, e, b, view, kopecks(100), nil, map[uuid.UUID]int{d.x: 1})
	})

	t.Run("Catalog failure after commit", func(t *testing.T) {
		b := basketRegister(t, e)
		key, err := basketrepo.BasketKey(b.account.ID)
		mustE2E(t, err)
		var armed atomic.Bool
		armed.Store(true)
		defer armed.Store(false)
		var successes atomic.Int32
		var watch atomic.Bool
		watch.Store(true)
		defer watch.Store(false)
		fault := make(chan error, 1)
		e.basketWrite.AddHook(basketProcessHook{process: func(ctx context.Context, cmd redis.Cmder, next redis.ProcessHook) error {
			err := next(ctx, cmd)
			if !watch.Load() || err != nil || (cmd.Name() != "evalsha" && cmd.Name() != "eval") {
				return err
			}
			successes.Add(1)
			if armed.CompareAndSwap(true, false) {
				_, breakErr := e.pool.Exec(e.ctx, "ALTER TABLE catalog.products RENAME COLUMN title TO basket_fault_title")
				fault <- breakErr
			}
			return err
		}})
		res := basketCall(t, e, b, addBasketItem(d.x, 1), "empty")
		select {
		case err := <-fault:
			mustE2E(t, err)
		default:
			t.Fatal("Redis completion hook did not run")
		}
		recovered := false
		t.Cleanup(func() {
			if !recovered {
				_, err := e.pool.Exec(e.ctx, "ALTER TABLE catalog.products RENAME COLUMN basket_fault_title TO title")
				if err != nil {
					t.Errorf("restore Catalog fixture: %v", err)
				}
			}
		})
		expectHTTP(t, res, 503, "basket_mutation_committed_view_unavailable")
		assertNoBasketDetails(t, res, key)
		before := readBasketRedis(t, e, b.account.ID)
		if successes.Load() != 1 || before.fields[d.x.String()] != "1" || before.fields["_revision"] == "" {
			t.Fatalf("confirmed state changed or retried: %+v", before)
		}
		read := basketCall(t, e, b, getBasket(), "")
		expectHTTP(t, read, 503, "basket_catalog_unavailable")
		assertNoBasketDetails(t, read, key)
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
		_, err = e.pool.Exec(e.ctx, "ALTER TABLE catalog.products RENAME COLUMN basket_fault_title TO title")
		mustE2E(t, err)
		recovered = true
		view := basketOK(t, basketCall(t, e, b, getBasket(), ""))
		assertBasketView(t, e, b, view, kopecks(100), nil, map[uuid.UUID]int{d.x: 1})
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	})

	t.Run("HTTP response lost after commit", func(t *testing.T) {
		b := basketRegister(t, e)
		router := e.imageRouter(e.images)
		delivered := make(chan e2eResponse, 1)
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, r)
			delivered <- e2eResponse{status: recorder.Code, body: recorder.Body.Bytes(), header: recorder.Header()}
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		local := *e
		local.server = server
		client := local.client(t, false)
		client.Jar = b.client.Jar
		req := addBasketItem(d.y, 1)
		_, err := local.send(client, req.method, req.path, basketInput(req, b, "empty"))
		if !errors.Is(err, io.EOF) {
			t.Fatalf("client error=%v want EOF", err)
		}
		select {
		case response := <-delivered:
			if response.header.Get("Cache-Control") != "no-store" {
				t.Fatal("lost response did not have no-store")
			}
			written := basketOK(t, response)
			fetched := basketOK(t, basketCall(t, e, b, getBasket(), ""))
			assertBasketView(t, e, b, fetched, kopecks(300), nil, map[uuid.UUID]int{d.y: 1})
			if written.expected() != fetched.expected() {
				t.Fatal("HTTP response loss changed committed revision")
			}
		default:
			t.Fatal("production router did not complete before socket close")
		}
	})

	t.Run("infrastructure boundaries", func(t *testing.T) {
		b := basketRegister(t, e)
		view := basketOK(t, basketCall(t, e, b, addBasketItem(d.x, 1), "empty"))
		key, err := basketrepo.BasketKey(b.account.ID)
		mustE2E(t, err)
		before := readBasketRedis(t, e, b.account.ID)
		var failAuth, failBasket atomic.Bool
		var hitAuth, hitBasket atomic.Int32
		e.redis.AddHook(basketProcessHook{process: func(ctx context.Context, cmd redis.Cmder, next redis.ProcessHook) error {
			switch {
			case failAuth.Load() && cmd.Name() == "hgetall":
				hitAuth.Add(1)
				return redis.ErrClosed
			case failBasket.Load() && (cmd.Name() == "evalsha_ro" || cmd.Name() == "eval_ro"):
				hitBasket.Add(1)
				return redis.ErrClosed
			default:
				return next(ctx, cmd)
			}
		}})
		failAuth.Store(true)
		authFailure := basketCall(t, e, b, getBasket(), "")
		failAuth.Store(false)
		expectHTTP(t, authFailure, 503, "service_unavailable")
		assertNoBasketDetails(t, authFailure, key)
		failBasket.Store(true)
		basketFailure := basketCall(t, e, b, getBasket(), "")
		failBasket.Store(false)
		expectHTTP(t, basketFailure, 503, "basket_redis_unavailable")
		assertNoBasketDetails(t, basketFailure, key)
		if hitAuth.Load() != 1 || hitBasket.Load() != 1 {
			t.Fatal("unexpected dependency failure call count")
		}
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))

		_, err = e.pool.Exec(e.ctx, "ALTER TABLE auth.accounts RENAME COLUMN auth_version TO basket_fault_auth_version")
		mustE2E(t, err)
		authFailure = basketCall(t, e, b, getBasket(), "")
		_, err = e.pool.Exec(e.ctx, "ALTER TABLE auth.accounts RENAME COLUMN basket_fault_auth_version TO auth_version")
		mustE2E(t, err)
		expectHTTP(t, authFailure, 503, "service_unavailable")
		assertNoBasketDetails(t, authFailure, key)
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))

		// A test-only client hook brings down the write boundary without touching Auth.
		var failCleanup atomic.Bool
		e.basketWrite.AddHook(basketProcessHook{process: func(ctx context.Context, cmd redis.Cmder, next redis.ProcessHook) error {
			if failCleanup.Load() && (cmd.Name() == "evalsha" || cmd.Name() == "eval") {
				return redis.ErrClosed
			}
			return next(ctx, cmd)
		}})
		failCleanup.Store(true)
		_, err = e.basket.ClearIfRevision(e.ctx, b.account.ID, *view.Revision)
		failCleanup.Store(false)
		if !errors.Is(err, redis.ErrClosed) {
			t.Fatalf("cleanup hid underlying failure: %v", err)
		}
		assertBasketUnchanged(t, before, readBasketRedis(t, e, b.account.ID))
	})
}

func assertNoBasketDetails(t *testing.T, response e2eResponse, key string) {
	t.Helper()
	for _, secret := range []string{key, "127.0.0.1", "basket_fault_title", "connection pool", "SELECT", "EOF"} {
		if strings.Contains(string(response.body), secret) {
			t.Fatalf("leaked dependency details: %s", response.body)
		}
	}
}
