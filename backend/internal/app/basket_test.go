package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	basketrepo "github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
	redisclient "github.com/nemolucky/SLOY/backend/pkg/redis"
	"github.com/redis/go-redis/v9"
)

func TestBasketCatalogAdapter(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x, y, missing, imageID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	lookupErr := errors.New("Catalog unavailable")
	first := domain.AvailableProduct{ID: x, Title: "Cake", Price: 8500, Unit: domain.UnitPiece, MainImageID: imageID}
	second := domain.AvailableProduct{ID: y, Title: "Set", Price: 12500, Unit: domain.UnitSet, MainImageID: imageID}
	for _, tc := range []struct {
		name string
		from []domain.AvailableProduct
		want []basket.AvailableProduct
		err  error
	}{
		{"multiple with missing ID", []domain.AvailableProduct{first, second}, []basket.AvailableProduct{
			{ID: x, Title: "Cake", UnitPrice: 8500, Unit: "piece", MainImageID: imageID},
			{ID: y, Title: "Set", UnitPrice: 12500, Unit: "set", MainImageID: imageID},
		}, nil},
		{"empty", nil, []basket.AvailableProduct{}, nil},
		{"failure", nil, nil, lookupErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids := []uuid.UUID{x, missing, y}
			calls := 0
			adapter := basketCatalog{lookup: func(gotCtx context.Context, gotIDs []uuid.UUID) ([]domain.AvailableProduct, error) {
				calls++
				if gotCtx != ctx || !slices.Equal(gotIDs, ids) {
					t.Fatalf("lookup got context %v and IDs %v", gotCtx, gotIDs)
				}
				return tc.from, tc.err
			}}
			got, err := adapter.LookupAvailable(ctx, ids)
			if calls != 1 || !errors.Is(err, tc.err) || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("adapter result: calls=%d projection=%+v err=%v", calls, got, err)
			}
		})
	}
}

func TestBasketCatalogIntegration(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" || os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 and SLOY_REDIS_TEST=1 for disposable PostgreSQL and Redis")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	address := startE2EContainer(t, ctx, "5432", "-e", "POSTGRES_USER=e2e", "-e", "POSTGRES_PASSWORD=e2e-only", "-e", "POSTGRES_DB=e2e", "postgres:18-alpine")
	dsn := "postgres://e2e:e2e-only@" + address + "/e2e?sslmode=disable"
	migrateE2EPostgres(t, ctx, dsn)
	pool, err := pgxpool.New(ctx, dsn)
	mustE2E(t, err)
	read := testutil.DisposableRedis(t, ctx)
	write := redisclient.NewMutationClient(redisclient.Config{Addr: read.Options().Addr})
	// This composition path needs an Images service instance, but never uses S3.
	deps := &shared.Shared{Postgres: pool, Redis: read, BasketMutations: write, Minio: new(minio.Client)}
	t.Cleanup(func() {
		_ = write.Close()
		pool.Close()
	})
	cfg := e2eConfig(dsn, read.Options().Addr, config.S3Config{Bucket: "sloy-test", OperationTimeout: time.Second})
	log := slog.Default()
	app, err := assembleApplication(cfg, deps, mail.NewLogProvider(log), log)
	mustE2E(t, err)
	service := app.basket

	var accountID, x, y, root, leaf, imageID uuid.UUID
	mustE2E(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts(email) VALUES ('basket@example.test') RETURNING id").Scan(&accountID))
	mustE2E(t, pool.QueryRow(ctx, "INSERT INTO catalog.categories(title) VALUES ('Basket root') RETURNING id").Scan(&root))
	mustE2E(t, pool.QueryRow(ctx, "INSERT INTO catalog.categories(title,parent_id) VALUES ('Basket leaf',$1) RETURNING id", root).Scan(&leaf))
	mustE2E(t, pool.QueryRow(ctx, `
		INSERT INTO media.images(uploaded_by,object_key,visibility,status,content_type,size_bytes,upload_completed)
		VALUES ($1,'basket-test','public','ready','image/jpeg',100,true) RETURNING id`, accountID).Scan(&imageID))
	mustE2E(t, pool.QueryRow(ctx, "INSERT INTO catalog.products(title,price,unit,is_active) VALUES ('Cake',100,'piece',true) RETURNING id").Scan(&x))
	mustE2E(t, pool.QueryRow(ctx, "INSERT INTO catalog.products(title,price,unit,is_active) VALUES ('Set',300,'set',true) RETURNING id").Scan(&y))
	_, err = pool.Exec(ctx, `INSERT INTO catalog.product_categories(product_id,category_id) VALUES ($1,$3),($2,$3)`, x, y, leaf)
	mustE2E(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO catalog.product_images(product_id,image_id) VALUES ($1,$3),($2,$3)`, x, y, imageID)
	mustE2E(t, err)

	cart, err := service.Add(ctx, accountID, nil, x, 2)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 200, 2)
	cart, err = service.Get(ctx, accountID)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 200, 2)
	item := cart.Items[0]
	if item.ProductID != x || item.Title == nil || *item.Title != "Cake" || item.Unit == nil || *item.Unit != "piece" ||
		item.ImageID == nil || *item.ImageID != imageID {
		t.Fatalf("unexpected product projection: %+v", item)
	}
	cart, err = service.Add(ctx, accountID, cart.Revision, y, 1)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 500, 3)
	revision := *cart.Revision
	key, err := basketrepo.BasketKey(accountID)
	mustE2E(t, err)
	mustE2E(t, read.PExpire(ctx, key, time.Hour).Err())
	expiry, err := read.PExpireTime(ctx, key).Result()
	mustE2E(t, err)

	_, err = pool.Exec(ctx, "UPDATE catalog.products SET price=150 WHERE id=$1", x)
	mustE2E(t, err)
	cart, err = service.Get(ctx, accountID)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 600, 3)
	currentExpiry, err := read.PExpireTime(ctx, key).Result()
	mustE2E(t, err)
	if currentExpiry != expiry || cart.Revision == nil || *cart.Revision != revision {
		t.Fatalf("price lookup changed Redis expiry or revision: %v %v", currentExpiry, cart.Revision)
	}

	_, err = pool.Exec(ctx, "UPDATE catalog.products SET is_active=false WHERE id=$1", x)
	mustE2E(t, err)
	cart, err = service.Get(ctx, accountID)
	mustE2E(t, err)
	assertBasketUnavailable(t, cart, x, 2, revision)
	_, err = service.Add(ctx, accountID, &revision, x, 1)
	assertBasketError(t, err, basket.ErrProductUnavailable)
	_, err = service.SetQuantity(ctx, accountID, &revision, x, 3)
	assertBasketError(t, err, basket.ErrProductUnavailable)
	cart, err = service.SetQuantity(ctx, accountID, &revision, x, 1)
	mustE2E(t, err)
	revision = *cart.Revision
	assertBasketUnavailable(t, cart, x, 1, revision)
	cart, err = service.Remove(ctx, accountID, &revision, x)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 300, 1)
	revision = *cart.Revision

	_, err = pool.Exec(ctx, "UPDATE catalog.categories SET is_active=false WHERE id=$1", root)
	mustE2E(t, err)
	cart, err = service.Get(ctx, accountID)
	mustE2E(t, err)
	assertBasketUnavailable(t, cart, y, 1, revision)
	_, err = pool.Exec(ctx, "UPDATE catalog.products SET is_active=false WHERE id=$1", y)
	mustE2E(t, err)
	_, err = pool.Exec(ctx, "UPDATE catalog.categories SET is_active=true WHERE id=$1", root)
	mustE2E(t, err)
	_, err = pool.Exec(ctx, "UPDATE catalog.products SET is_active=true WHERE id=$1", y)
	mustE2E(t, err)
	cart, err = service.Get(ctx, accountID)
	mustE2E(t, err)
	assertBasketSubtotal(t, cart, 300, 1)
	if *cart.Revision != revision {
		t.Fatal("reactivation changed Basket revision")
	}

	// Close the real SQL pool exactly after Redis confirms the write, with
	// no production hook or changes to either application service.
	hook := &basketCatalogFailure{closePool: pool.Close}
	write.AddHook(hook)
	_, err = service.Add(ctx, accountID, &revision, y, 1)
	var committed *basket.CommittedError
	if !errors.As(err, &committed) || committed.Revision == nil || *committed.Revision == revision || hook.writes != 1 {
		t.Fatalf("confirmed write with failed view: err=%v completed scripts=%d", err, hook.writes)
	}
	assertBasketError(t, err, basket.ErrCatalogUnavailable)
	fields, err := read.HGetAll(ctx, key).Result()
	mustE2E(t, err)
	if fields["_revision"] != committed.Revision.String() || fields[y.String()] != "2" {
		t.Fatalf("committed state did not survive enrichment failure: %v", fields)
	}
	_, err = service.Get(ctx, accountID)
	assertBasketError(t, err, basket.ErrCatalogUnavailable)
	empty, err := service.Get(ctx, uuid.New())
	mustE2E(t, err)
	if len(empty.Items) != 0 || empty.Revision != nil {
		t.Fatalf("expected empty without PostgreSQL: %+v", empty)
	}
	empty, err = service.Clear(ctx, accountID, committed.Revision)
	mustE2E(t, err)
	if len(empty.Items) != 0 || empty.Revision != nil {
		t.Fatalf("clear depended on Catalog: %+v", empty)
	}
}

type basketCatalogFailure struct {
	closePool func()
	writes    int
}

func (*basketCatalogFailure) DialHook(next redis.DialHook) redis.DialHook { return next }
func (*basketCatalogFailure) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *basketCatalogFailure) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if err == nil && (cmd.Name() == "evalsha" || cmd.Name() == "eval") {
			h.writes++
			if h.writes == 1 {
				h.closePool()
			}
		}
		return err
	}
}

func assertBasketError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func assertBasketSubtotal(t *testing.T, view basket.View, want int64, quantity int) {
	t.Helper()
	if !view.CanCheckout || view.Revision == nil || view.SubtotalPrice == nil || *view.SubtotalPrice != want || view.TotalQuantity != quantity {
		t.Fatalf("unexpected Basket view, want subtotal %d and quantity %d: %+v", want, quantity, view)
	}
}

func assertBasketUnavailable(t *testing.T, view basket.View, productID uuid.UUID, quantity int, revision uuid.UUID) {
	t.Helper()
	if view.CanCheckout || view.SubtotalPrice != nil || view.Revision == nil || *view.Revision != revision ||
		!slices.Equal(view.CheckoutBlockers, []basket.Blocker{basket.UnavailableItems}) {
		t.Fatalf("unexpected unavailable Basket: %+v", view)
	}
	for _, item := range view.Items {
		if item.ProductID != productID {
			continue
		}
		if item.IsAvailable || item.Quantity != quantity || item.Title != nil || item.Unit != nil ||
			item.UnitPrice != nil || item.TotalPrice != nil || item.ImageID != nil {
			t.Fatalf("unavailable item leaked metadata or changed quantity: %+v", item)
		}
		return
	}
	t.Fatal("unavailable item disappeared")
}
