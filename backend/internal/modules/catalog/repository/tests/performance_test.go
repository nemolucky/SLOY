package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
)

type countStatements int

func (c *countStatements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	(*c)++
	return ctx
}
func (*countStatements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func testListingBudget(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	root := category(t, ctx, r, nil, "Measured root")
	leaf := category(t, ctx, r, &root.ID, "Measured leaf")
	owner := uploader(t, ctx, pool)
	imageID := image(t, ctx, pool, owner, "public", "ready")
	const dataset = 600
	_, err := pool.Exec(ctx, `
  WITH p AS (
   INSERT INTO catalog.products(title,price,unit,is_active)
   SELECT 'Measured item '||n,n,'piece',n%5<>0 FROM generate_series(1,$1::int) n RETURNING id
  ), memberships AS (
   INSERT INTO catalog.product_categories(product_id,category_id)
   SELECT id,category_id FROM p CROSS JOIN unnest($2::uuid[]) AS category_id
  )
  INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$3 FROM p
 `, dataset, []uuid.UUID{root.ID, leaf.ID}, imageID)
	must(t, err)
	cfg := pool.Config()
	cfg.MaxConns = 1
	var statements countStatements
	cfg.ConnConfig.Tracer = &statements
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	defer traced.Close()
	must(t, traced.Ping(ctx))
	read := repository.NewPostgres(traced)
	filter := domain.ListFilter{CategoryID: &root.ID, Search: "Measured item", Sort: "price_asc", Limit: 100, Offset: 100}
	for _, scenario := range []struct {
		name string
		run  func() (int, error)
	}{
		{"public list", func() (int, error) { p, err := read.ListPublicProducts(ctx, filter); return len(p.Items), err }},
		{"admin list", func() (int, error) { p, err := read.ListAdminProducts(ctx, filter, nil); return len(p.Items), err }},
		{"public category tree", func() (int, error) { p, err := read.PublicCategories(ctx); return len(p), err }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			const samples = 8
			start := time.Now()
			for range samples {
				before := statements
				size, err := scenario.run()
				must(t, err)
				if size == 0 || statements-before != 1 {
					t.Fatalf("result size=%d, SQL statements=%d", size, statements-before)
				}
			}
			t.Logf("catalog sanity: %d inserted products, %d calls x 1 statement, mean=%s (limit 100, offset 100 for lists)", dataset, samples, time.Since(start)/samples)
		})
	}
}
