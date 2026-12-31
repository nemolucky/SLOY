package repository_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
)

func testAvailableProducts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	root := category(t, ctx, r, nil, "Batch root")
	leaf := category(t, ctx, r, &root.ID, "Batch leaf")
	inactive := category(t, ctx, r, &root.ID, "Batch inactive")
	hiddenRoot := category(t, ctx, r, nil, "Batch hidden root")
	hiddenLeaf := category(t, ctx, r, &hiddenRoot.ID, "Batch hidden leaf")
	_, err := pool.Exec(ctx, "UPDATE catalog.categories SET is_active=false WHERE id=ANY($1::uuid[])", []uuid.UUID{inactive.ID, hiddenRoot.ID})
	must(t, err)

	owner := uploader(t, ctx, pool)
	ready := image(t, ctx, pool, owner, "public", "ready")
	tied := image(t, ctx, pool, owner, "public", "ready")
	later := image(t, ctx, pool, owner, "public", "ready")
	private := image(t, ctx, pool, owner, "private", "ready")
	pending := image(t, ctx, pool, owner, "public", "pending")
	deleted := image(t, ctx, pool, owner, "public", "deleted")
	badMIME := image(t, ctx, pool, owner, "public", "ready")
	incomplete := image(t, ctx, pool, owner, "public", "ready")
	_, err = pool.Exec(ctx, "UPDATE media.images SET content_type='image/gif' WHERE id=$1", badMIME)
	must(t, err)
	_, err = pool.Exec(ctx, "UPDATE media.images SET upload_completed=false WHERE id=$1", incomplete)
	must(t, err)
	extra := image(t, ctx, pool, owner, "public", "ready")
	newProduct := func(title string, active bool, categories, images []uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		must(t, pool.QueryRow(ctx, `
			INSERT INTO catalog.products(title,price,unit,is_active)
			VALUES ($1,100,'set',$2) RETURNING id`, title, active).Scan(&id))
		_, err := pool.Exec(ctx, `INSERT INTO catalog.product_categories(product_id,category_id)
			SELECT $1,category_id FROM unnest($2::uuid[]) AS category_id`, id, categories)
		must(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO catalog.product_images(product_id,image_id,sort_order)
			SELECT $1,image_id,ordinality-1 FROM unnest($2::uuid[]) WITH ORDINALITY AS gallery(image_id,ordinality)`, id, images)
		must(t, err)
		return id
	}

	cases := []struct {
		name       string
		active     bool
		categories []uuid.UUID
		images     []uuid.UUID
	}{
		{"ties", true, []uuid.UUID{leaf.ID, hiddenLeaf.ID}, []uuid.UUID{private, tied, ready, later}},
		{"another effective category", true, []uuid.UUID{hiddenLeaf.ID, root.ID}, []uuid.UUID{ready}},
		{"inactive", false, []uuid.UUID{leaf.ID}, []uuid.UUID{ready}},
		{"inactive category", true, []uuid.UUID{inactive.ID}, []uuid.UUID{ready}},
		{"inactive ancestor", true, []uuid.UUID{hiddenLeaf.ID}, []uuid.UUID{ready}},
		{"missing membership", true, nil, []uuid.UUID{ready}},
		{"missing image", true, []uuid.UUID{leaf.ID}, nil},
		{"private", true, []uuid.UUID{leaf.ID}, []uuid.UUID{private}},
		{"pending", true, []uuid.UUID{leaf.ID}, []uuid.UUID{pending}},
		{"deleted", true, []uuid.UUID{leaf.ID}, []uuid.UUID{deleted}},
		{"unsupported MIME", true, []uuid.UUID{leaf.ID}, []uuid.UUID{badMIME}},
		{"incomplete upload", true, []uuid.UUID{leaf.ID}, []uuid.UUID{incomplete}},
		{"oversized gallery", true, []uuid.UUID{leaf.ID}, []uuid.UUID{ready, tied, later, private, pending, extra}},
		{"invalid\tmetadata", true, []uuid.UUID{leaf.ID}, []uuid.UUID{ready}},
	}
	ids := make([]uuid.UUID, 0, len(cases)+1)
	for _, tc := range cases {
		ids = append(ids, newProduct("Batch "+tc.name, tc.active, tc.categories, tc.images))
	}
	missingID := uuid.New()
	ids = append(ids, missingID)
	_, err = pool.Exec(ctx, "UPDATE catalog.product_images SET sort_order=1 WHERE product_id=$1 AND image_id=$2", ids[0], ready)
	must(t, err)

	products, err := r.GetAvailableProducts(ctx, ids)
	must(t, err)
	page, err := r.ListPublicProducts(ctx, domain.ListFilter{Search: "Batch", Limit: 50})
	must(t, err)
	if len(products) != 2 || len(page.Items) != 2 {
		t.Fatalf("batch returned %d products, public list returned %d", len(products), len(page.Items))
	}
	projected := make(map[uuid.UUID]domain.AvailableProduct, len(products))
	for _, product := range products {
		projected[product.ID] = product
	}
	for _, card := range page.Items {
		product, ok := projected[card.ID]
		if !ok || card.ImageID == nil || product.MainImageID != *card.ImageID ||
			product.Title != card.Title || product.Price != card.Price || product.Unit != card.Unit {
			t.Fatalf("projection differs from public list: %+v, %+v", product, card)
		}
	}
	for i, id := range ids {
		detail, err := r.GetPublicProductDetails(ctx, id)
		product, found := projected[id]
		if errors.Is(err, domain.ErrProductNotFound) {
			if found {
				t.Fatalf("public detail hides %s, but batch returned %+v", id, product)
			}
			continue
		}
		must(t, err)
		if !found || len(detail.Images) == 0 || product.MainImageID != detail.Images[0].ImageID {
			t.Fatalf("detail parity failed at index %d: %+v / %+v", i, product, detail.Images)
		}
	}
	wantImage := ready
	if tied.String() < ready.String() {
		wantImage = tied
	}
	if projected[ids[0]].MainImageID != wantImage {
		t.Fatalf("main image UUID tie-breaker failed: %+v", projected[ids[0]])
	}
	_, err = pool.Exec(ctx, "UPDATE catalog.products SET title='Batch updated',price=345 WHERE id=$1", ids[0])
	must(t, err)
	single, err := r.GetAvailableProducts(ctx, ids[:1])
	must(t, err)
	if len(single) != 1 || single[0].Title != "Batch updated" || single[0].Price != 345 || single[0].Unit != domain.UnitSet {
		t.Fatalf("unexpected current projection: %+v", single)
	}

	cfg := pool.Config()
	failedPool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	failedPool.Close()
	unavailable := repository.NewPostgres(failedPool)
	empty, err := unavailable.GetAvailableProducts(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty input touched the DB: %v %v", empty, err)
	}
	for _, invalid := range [][]uuid.UUID{{uuid.Nil}, {ids[0], ids[0]}, make([]uuid.UUID, 51)} {
		if _, err := unavailable.GetAvailableProducts(ctx, invalid); !errors.Is(err, domain.ErrInvalidProductBatch) {
			t.Fatalf("invalid input error: %v", err)
		}
	}
	if _, err := unavailable.GetAvailableProducts(ctx, ids[:1]); !errors.Is(err, repository.ErrUnavailable) {
		t.Fatalf("database failure hidden: %v", err)
	}
}

type batchTrace struct {
	captureQuery
	statements int
}

func (c *batchTrace) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	c.statements++
	return c.captureQuery.TraceQueryStart(ctx, conn, data)
}

func testAvailableProductsPlan(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	root := category(t, ctx, r, nil, "Batch plan root")
	leaf := category(t, ctx, r, &root.ID, "Batch plan leaf")
	imageID := image(t, ctx, pool, uploader(t, ctx, pool), "public", "ready")
	const dataset = 6000
	_, err := pool.Exec(ctx, `
		WITH p AS (
			INSERT INTO catalog.products(title,price,unit,is_active)
			SELECT 'Batch plan '||n,n,'piece',n%5<>0 FROM generate_series(1,$1::int) n RETURNING id
		), memberships AS (
			INSERT INTO catalog.product_categories(product_id,category_id)
			SELECT id,category_id FROM p CROSS JOIN unnest($2::uuid[]) AS category_id
		)
		INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$3 FROM p
	`, dataset, []uuid.UUID{root.ID, leaf.ID}, imageID)
	must(t, err)
	_, err = pool.Exec(ctx, "ANALYZE catalog.products, catalog.categories, catalog.product_categories, catalog.product_images, media.images")
	must(t, err)
	rows, err := pool.Query(ctx, "SELECT id FROM catalog.products WHERE title LIKE 'Batch plan %' AND is_active ORDER BY id LIMIT 50")
	must(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	must(t, err)
	if len(ids) != 50 {
		t.Fatalf("got %d sample IDs", len(ids))
	}

	trace := &batchTrace{}
	cfg := pool.Config()
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = trace
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	defer traced.Close()
	must(t, traced.Ping(ctx))
	read := repository.NewPostgres(traced)
	var version string
	must(t, pool.QueryRow(ctx, "SHOW server_version").Scan(&version))
	t.Logf("PostgreSQL %s, disposable Docker, seeded %d products and %d memberships", version, dataset, dataset*2)
	for _, size := range []int{1, 10, 50} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			trace.statements = 0
			got, err := read.GetAvailableProducts(ctx, ids[:size])
			must(t, err)
			if len(got) != size || trace.statements != 1 || !slices.Equal(gotIDs(got), ids[:size]) {
				t.Fatalf("batch size=%d, rows=%d, statements=%d", size, len(got), trace.statements)
			}
			rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+trace.statement, trace.args...)
			must(t, err)
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			must(t, err)
			t.Logf("%d IDs: %d SQL statement\n%s", size, trace.statements, strings.Join(lines, "\n"))
		})
	}
}

func gotIDs(products []domain.AvailableProduct) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(products))
	for _, product := range products {
		ids = append(ids, product.ID)
	}
	return ids
}
