package repository_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func TestCatalogPostgres(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool := testutil.DisposablePostgres(t, ctx)
	t.Run("hierarchy", func(t *testing.T) { testHierarchy(t, ctx, pool) })
	t.Run("locks", func(t *testing.T) { testLocks(t, ctx, pool) })
	t.Run("products and relationships", func(t *testing.T) { testProducts(t, ctx, pool) })
	t.Run("read projections and plans", func(t *testing.T) { testQueries(t, ctx, pool) })
	t.Run("listing query budget", func(t *testing.T) { testListingBudget(t, ctx, pool) })
	t.Run("available product parity", func(t *testing.T) { testAvailableProducts(t, ctx, pool) })
	t.Run("available product query plan", func(t *testing.T) { testAvailableProductsPlan(t, ctx, pool) })
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func category(t *testing.T, ctx context.Context, r *repository.Postgres, parent *uuid.UUID, title string) domain.Category {
	t.Helper()
	c, err := r.CreateCategory(ctx, parent, title)
	must(t, err)
	return c
}

func product(t *testing.T, ctx context.Context, r *repository.Postgres, title string) domain.Product {
	t.Helper()
	p, err := r.CreateProduct(ctx, domain.Product{Title: title, Unit: domain.UnitSet, Price: domain.MaxPrice, IsActive: true})
	must(t, err)
	return p
}

func testHierarchy(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	root := category(t, ctx, r, nil, "Hierarchy root")
	child := category(t, ctx, r, &root.ID, "Hierarchy child")
	leaf := category(t, ctx, r, &child.ID, "Hierarchy leaf")
	if root.ParentID != nil || !root.IsActive || child.ParentID == nil || *child.ParentID != root.ID {
		t.Fatal("unexpected category defaults")
	}
	h, err := r.CategoryHierarchy(ctx, child.ID)
	must(t, err)
	if h.Depth != 2 || h.Height != 2 || !h.EffectiveActive || len(h.Ancestors) != 2 || h.Ancestors[1] != root.ID ||
		len(h.Descendants) != 1 || h.Descendants[0] != leaf.ID {
		t.Fatalf("hierarchy: %+v", h)
	}
	root.IsActive = false
	_, err = r.UpdateCategory(ctx, root)
	must(t, err)
	h, err = r.CategoryHierarchy(ctx, leaf.ID)
	must(t, err)
	if h.EffectiveActive {
		t.Fatal("child visible through inactive root")
	}
	got, err := r.GetCategory(ctx, child.ID)
	must(t, err)
	if !got.IsActive {
		t.Fatal("parent deactivation changed child flags")
	}
	batch, err := r.CategoriesByID(ctx, []uuid.UUID{child.ID, uuid.New()})
	must(t, err)
	if len(batch) != 1 || batch[0].EffectiveActive {
		t.Fatalf("batch: %+v", batch)
	}
	_, err = r.GetCategory(ctx, uuid.New())
	if !errors.Is(err, domain.ErrCategoryNotFound) {
		t.Fatalf("missing category: %v", err)
	}
	missing := uuid.New()
	_, err = r.CreateCategory(ctx, &missing, "Unknown parent")
	var pgErr *pgconn.PgError
	if !errors.Is(err, repository.ErrConstraint) || !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("FK error: %v", err)
	}
	// Legacy or out-of-band writes can create a chain longer than the domain limit.
	deep := category(t, ctx, r, &leaf.ID, "Depth four")
	h, err = r.CategoryHierarchy(ctx, deep.ID)
	if !errors.Is(err, domain.ErrInvalidTree) || h.Depth != 4 {
		t.Fatalf("deep hierarchy: %+v, %v", h, err)
	}
	// A direct self-reference is constrained, but longer cycles are not.
	_, err = pool.Exec(ctx, "UPDATE catalog.categories SET parent_id=$1 WHERE id=$2", leaf.ID, root.ID)
	must(t, err)
	defer func() {
		_, err := pool.Exec(ctx, "UPDATE catalog.categories SET parent_id=NULL WHERE id=$1", root.ID)
		must(t, err)
	}()
	if _, err = r.CategoryHierarchy(ctx, child.ID); !errors.Is(err, domain.ErrInvalidTree) {
		t.Fatalf("cycle: %v", err)
	}
	if _, err = r.ListCategories(ctx); !errors.Is(err, domain.ErrInvalidTree) {
		t.Fatalf("admin tree: %v", err)
	}
	published, err := r.PublicCategories(ctx)
	must(t, err)
	if len(published) != 0 {
		t.Fatalf("public tree contains damaged branches: %+v", published)
	}
	_, err = pool.Exec(ctx, "DELETE FROM catalog.categories WHERE id=$1", deep.ID)
	must(t, err)
}

func testLocks(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	tx := postgres.NewTxManager(pool)
	for _, lock := range []func(context.Context) error{r.LockCategoryTree, r.LockCategoryTreeShared} {
		if err := lock(ctx); !errors.Is(err, postgres.ErrTransactionRequired) {
			t.Fatalf("standalone advisory lock: %v", err)
		}
	}
	if _, err := r.GetProductForUpdate(ctx, uuid.New()); !errors.Is(err, postgres.ErrTransactionRequired) {
		t.Fatalf("standalone row lock: %v", err)
	}
	for _, tc := range []struct {
		name                              string
		sharedOwner, sharedWaiter, blocks bool
	}{
		{"exclusive blocks exclusive", false, false, true},
		{"shared allows shared", true, true, false},
		{"shared blocks exclusive", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			choose := func(shared bool) func(context.Context) error {
				if shared {
					return r.LockCategoryTreeShared
				}
				return r.LockCategoryTree
			}
			rollback := errors.New("rollback owner")
			err := tx.WithTx(ctx, func(owner context.Context) error {
				must(t, choose(tc.sharedOwner)(owner))
				wait, stop := context.WithTimeout(ctx, 250*time.Millisecond)
				defer stop()
				err := tx.WithTx(wait, choose(tc.sharedWaiter))
				if tc.blocks && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("blocked waiter: %v", err)
				}
				if !tc.blocks {
					must(t, err)
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatalf("owner: %v", err)
			}
			must(t, tx.WithTx(ctx, r.LockCategoryTree))
		})
	}
	c := category(t, ctx, r, nil, "Before lock")
	locked, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- tx.WithTx(ctx, func(owner context.Context) error {
			if err := r.LockCategoryTree(owner); err != nil {
				return err
			}
			close(locked)
			<-release
			c.IsActive = false
			_, err := r.UpdateCategory(owner, c)
			return err
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("lock owner: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waiting := make(chan int32, 1)
	read := make(chan error, 1)
	go func() {
		read <- tx.WithTx(ctx, func(waiter context.Context) error {
			db, err := postgres.Executor(waiter, pool)
			if err != nil {
				return err
			}
			var pid int32
			if err = db.QueryRow(waiter, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
				return err
			}
			waiting <- pid
			if err = r.LockCategoryTreeShared(waiter); err != nil {
				return err
			}
			h, err := r.CategoryHierarchy(waiter, c.ID)
			if err == nil && h.EffectiveActive {
				return errors.New("stale hierarchy snapshot")
			}
			return err
		})
	}()
	func() {
		defer close(release)
		select {
		case pid := <-waiting:
			waitForLock(t, ctx, pool, pid, "advisory")
		case err := <-read:
			t.Fatalf("waiter: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}()
	must(t, <-done)
	must(t, <-read)
}

func waitForLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pid int32, event string) {
	t.Helper()
	deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		must(t, pool.QueryRow(deadline, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE pid=$1 AND wait_event_type='Lock' AND ($2='' OR wait_event=$2))`, pid, event).Scan(&waiting))
		if waiting {
			return
		}
		select {
		case <-deadline.Done():
			t.Fatal("lock wait was not observed")
		case <-ticker.C:
		}
	}
}

func image(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner uuid.UUID, visibility, status string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, pool.QueryRow(ctx, `INSERT INTO media.images(uploaded_by,object_key,visibility,status,content_type,size_bytes,upload_completed,deleted_at)
	VALUES ($1,$2,$3,$4,'image/jpeg',100,$4='ready',CASE WHEN $4='deleted' THEN now() END) RETURNING id`, owner, uuid.NewString(), visibility, status).Scan(&id))
	return id
}

func uploader(t *testing.T, ctx context.Context, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts(email) VALUES ($1) RETURNING id", uuid.NewString()+"@example.test").Scan(&id))
	return id
}

func testProducts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	r := repository.NewPostgres(pool)
	tx := postgres.NewTxManager(pool)
	p := product(t, ctx, r, "Persistence cake")
	if p.IsActive || p.Price != domain.MaxPrice || p.Unit != domain.UnitSet || p.Description != nil || p.WeightGrams != nil {
		t.Fatalf("product defaults: %+v", p)
	}
	_, err := r.GetProduct(ctx, uuid.New())
	if !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("missing product: %v", err)
	}
	if n, err := r.GetNutrition(ctx, p.ID); n != nil || err != nil {
		t.Fatalf("missing nutrition: %v %v", n, err)
	}
	for _, value := range []int32{0, 1, 100, 520, 10000, 32050, 9999999} {
		must(t, r.UpsertNutrition(ctx, p.ID, domain.Nutrition{Calories: &value}))
		n, err := r.GetNutrition(ctx, p.ID)
		must(t, err)
		if n == nil || n.Calories == nil || *n.Calories != value || n.Fat != nil {
			t.Fatalf("numeric round trip %d: %+v", value, n)
		}
	}
	_, err = pool.Exec(ctx, "UPDATE catalog.nutrition_facts SET protein=101 WHERE product_id=$1", p.ID)
	must(t, err)
	if _, err = r.GetNutrition(ctx, p.ID); !errors.Is(err, repository.ErrInvalidNumeric) {
		t.Fatalf("invalid legacy nutrition: %v", err)
	}
	must(t, r.DeleteNutrition(ctx, p.ID))
	if n, err := r.GetNutrition(ctx, p.ID); n != nil || err != nil {
		t.Fatalf("deleted nutrition: %v %v", n, err)
	}

	first := category(t, ctx, r, nil, "Persistence first")
	second := category(t, ctx, r, nil, "Persistence second")
	owner := uploader(t, ctx, pool)
	a := image(t, ctx, pool, owner, "public", "ready")
	b := image(t, ctx, pool, owner, "public", "ready")
	other := product(t, ctx, r, "Other cake")
	must(t, tx.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.GetProductForUpdate(ctx, p.ID); err != nil {
			return err
		}
		if err := r.ReplaceProductCategories(ctx, p.ID, []uuid.UUID{first.ID, second.ID}); err != nil {
			return err
		}
		return r.ReplaceProductGallery(ctx, p.ID, []uuid.UUID{a, b})
	}))
	var categoryCreated, imageCreated time.Time
	must(t, pool.QueryRow(ctx, "SELECT created_at FROM catalog.product_categories WHERE product_id=$1 AND category_id=$2", p.ID, first.ID).Scan(&categoryCreated))
	must(t, pool.QueryRow(ctx, "SELECT created_at FROM catalog.product_images WHERE product_id=$1 AND image_id=$2", p.ID, a).Scan(&imageCreated))
	original := p
	must(t, tx.WithTx(ctx, func(txCtx context.Context) error {
		locked, err := r.GetProductForUpdate(txCtx, p.ID)
		if err != nil {
			return err
		}
		locked.Title = "Renamed cake"
		updated, err := r.UpdateProduct(txCtx, locked)
		if err != nil {
			return err
		}
		if updated.Title != locked.Title || !updated.UpdatedAt.After(p.UpdatedAt) {
			t.Fatal("product timestamp/update mismatch")
		}
		if err = r.ReplaceProductCategories(txCtx, p.ID, []uuid.UUID{first.ID}); err != nil {
			return err
		}
		if err = r.ReplaceProductGallery(txCtx, p.ID, []uuid.UUID{b, a}); err != nil {
			return err
		}
		if _, err = r.GetProductForUpdate(txCtx, other.ID); err != nil {
			return err
		}
		return r.ReplaceProductGallery(txCtx, other.ID, []uuid.UUID{a})
	}))
	reordered, err := r.ProductGallery(ctx, p.ID)
	must(t, err)
	if len(reordered) != 2 || reordered[0].ImageID != b || reordered[1].SortOrder != 1 {
		t.Fatalf("gallery order: %+v", reordered)
	}
	admin, err := r.GetAdminProductDetails(ctx, p.ID)
	must(t, err)
	shared, err := r.GetAdminProductDetails(ctx, other.ID)
	must(t, err)
	if !slices.Equal(admin.Images, reordered) || len(shared.Images) != 1 ||
		shared.Images[0].ImageID != a || shared.Images[0].SortOrder != 0 {
		t.Fatalf("shared admin gallery: first=%+v second=%+v", admin.Images, shared.Images)
	}
	var same bool
	must(t, pool.QueryRow(ctx, `SELECT (SELECT created_at=$2 FROM catalog.product_categories WHERE product_id=$1 AND category_id=$3)
	AND (SELECT created_at=$4 FROM catalog.product_images WHERE product_id=$1 AND image_id=$5)`, p.ID, categoryCreated, first.ID, imageCreated, a).Scan(&same))
	if !same {
		t.Fatal("unchanged links lost their creation time")
	}

	rollback := errors.New("rollback changes")
	err = tx.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.GetProductForUpdate(ctx, p.ID); err != nil {
			return err
		}
		if err := r.ReplaceProductCategories(ctx, p.ID, nil); err != nil {
			return err
		}
		if err := r.ReplaceProductGallery(ctx, p.ID, nil); err != nil {
			return err
		}
		touched, err := r.TouchProduct(ctx, p.ID)
		if err != nil {
			return err
		}
		if !touched.UpdatedAt.After(original.UpdatedAt) {
			t.Fatal("touch did not update timestamp")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	links, err := r.ProductCategoryIDs(ctx, p.ID)
	must(t, err)
	reordered, err = r.ProductGallery(ctx, p.ID)
	must(t, err)
	if len(links) != 1 || links[0] != first.ID || len(reordered) != 2 {
		t.Fatal("rollback lost associations")
	}
	err = tx.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.GetProductForUpdate(ctx, p.ID); err != nil {
			return err
		}
		return r.ReplaceProductCategories(ctx, p.ID, []uuid.UUID{uuid.New()})
	})
	if !errors.Is(err, repository.ErrConstraint) {
		t.Fatalf("unknown category FK: %v", err)
	}
	must(t, tx.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.GetProductForUpdate(ctx, p.ID); err != nil {
			return err
		}
		if err := r.ReplaceProductCategories(ctx, p.ID, nil); err != nil {
			return err
		}
		return r.ReplaceProductGallery(ctx, p.ID, nil)
	}))
	links, err = r.ProductCategoryIDs(ctx, p.ID)
	must(t, err)
	reordered, err = r.ProductGallery(ctx, p.ID)
	must(t, err)
	if len(links) != 0 || len(reordered) != 0 {
		t.Fatal("empty replacement did not clear associations")
	}

	locked, release := make(chan struct{}), make(chan struct{})
	ownerDone := make(chan error, 1)
	go func() {
		ownerDone <- tx.WithTx(ctx, func(ctx context.Context) error {
			p, err := r.GetProductForUpdate(ctx, p.ID)
			if err != nil {
				return err
			}
			close(locked)
			<-release
			p.Title = "Committed while waiting"
			_, err = r.UpdateProduct(ctx, p)
			return err
		})
	}()
	select {
	case <-locked:
	case err := <-ownerDone:
		t.Fatalf("lock owner: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waiterPID := make(chan int32, 1)
	waiterDone := make(chan error, 1)
	go func() {
		waiterDone <- tx.WithTx(ctx, func(ctx context.Context) error {
			db, err := postgres.Executor(ctx, pool)
			if err != nil {
				return err
			}
			var pid int32
			if err = db.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
				return err
			}
			waiterPID <- pid
			current, err := r.GetProductForUpdate(ctx, p.ID)
			if err == nil && current.Title != "Committed while waiting" {
				return errors.New("row lock returned stale product")
			}
			return err
		})
	}()
	func() {
		defer close(release)
		select {
		case pid := <-waiterPID:
			waitForLock(t, ctx, pool, pid, "")
		case err := <-waiterDone:
			t.Fatalf("waiter: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}()
	must(t, <-ownerDone)
	must(t, <-waiterDone)
}

type captureQuery struct {
	statement string
	args      []any
}

func (c *captureQuery) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "WITH RECURSIVE category_tree") {
		c.statement, c.args = data.SQL, append([]any(nil), data.Args...)
	}
	return ctx
}

func (*captureQuery) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func testQueries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	tracer := &captureQuery{}
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = tracer
	queryPool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	defer queryPool.Close()
	r := repository.NewPostgres(queryPool)
	tx := postgres.NewTxManager(queryPool)
	explain := func(name string) {
		t.Helper()
		rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+tracer.statement, tracer.args...)
		must(t, err)
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(t, err)
		t.Logf("%s:\n%s", name, strings.Join(lines, "\n"))
	}
	root := category(t, ctx, r, nil, "Query root")
	leaf := category(t, ctx, r, &root.ID, "Query leaf")
	hidden := category(t, ctx, r, nil, "Query hidden root")
	hiddenLeaf := category(t, ctx, r, &hidden.ID, "Query hidden leaf")
	hidden.IsActive = false
	_, err = r.UpdateCategory(ctx, hidden)
	must(t, err)
	category(t, ctx, r, &root.ID, "Query empty")
	owner := uploader(t, ctx, pool)
	ready := image(t, ctx, pool, owner, "public", "ready")
	private := image(t, ctx, pool, owner, "private", "ready")
	pending := image(t, ctx, pool, owner, "public", "pending")
	deleted := image(t, ctx, pool, owner, "public", "deleted")
	makeProduct := func(title string, active bool, categories, images []uuid.UUID) uuid.UUID {
		p := product(t, ctx, r, title)
		must(t, tx.WithTx(ctx, func(ctx context.Context) error {
			if _, err := r.GetProductForUpdate(ctx, p.ID); err != nil {
				return err
			}
			if err := r.ReplaceProductCategories(ctx, p.ID, categories); err != nil {
				return err
			}
			// Legacy fixture writes intentionally bypass future image lifecycle validation.
			if err := r.ReplaceProductGallery(ctx, p.ID, images); err != nil {
				return err
			}
			if active {
				p.IsActive = true
				_, err := r.UpdateProduct(ctx, p)
				return err
			}
			return nil
		}))
		return p.ID
	}
	visible := makeProduct("Query 100%_! cake", true, []uuid.UUID{root.ID, leaf.ID, hiddenLeaf.ID}, []uuid.UUID{private, ready})
	second := makeProduct("Query 100XYZ cake", true, []uuid.UUID{leaf.ID}, []uuid.UUID{ready})
	invalid := makeProduct("Query unusable images", true, []uuid.UUID{leaf.ID}, []uuid.UUID{private, pending, deleted})
	makeProduct("Query inactive", false, []uuid.UUID{leaf.ID}, []uuid.UUID{ready})
	makeProduct("Query hidden", true, []uuid.UUID{hiddenLeaf.ID}, []uuid.UUID{ready})
	makeProduct("Query no category", true, nil, []uuid.UUID{ready})
	makeProduct("Query no image", true, []uuid.UUID{leaf.ID}, nil)
	filter := domain.ListFilter{CategoryID: &root.ID, Search: "Query", Sort: "price_asc", Limit: 1}
	page, err := r.ListPublicProducts(ctx, filter)
	must(t, err)
	explain("public list with category")
	if len(page.Items) != 1 || !page.HasMore || page.Items[0].ID != visible || page.Items[0].ImageID == nil || *page.Items[0].ImageID != ready {
		t.Fatalf("first page: %+v", page)
	}
	filter.Offset = 1
	page, err = r.ListPublicProducts(ctx, filter)
	must(t, err)
	if len(page.Items) != 1 || page.HasMore || page.Items[0].ID != second {
		t.Fatalf("second page: %+v", page)
	}
	page, err = r.ListPublicProducts(ctx, domain.ListFilter{Search: "100%_!", Limit: 20})
	must(t, err)
	explain("public list literal search")
	if len(page.Items) != 1 || page.Items[0].ID != visible {
		t.Fatalf("literal search: %+v", page)
	}
	page, err = r.ListPublicProducts(ctx, domain.ListFilter{CategoryID: &hidden.ID, Limit: 20})
	must(t, err)
	if len(page.Items) != 0 {
		t.Fatal("hidden subtree appeared")
	}
	_, err = r.ListPublicProducts(ctx, domain.ListFilter{Sort: "invalid", Limit: 20})
	if !errors.Is(err, domain.ErrInvalidList) {
		t.Fatalf("invalid sort: %v", err)
	}
	tree, err := r.PublicCategories(ctx)
	must(t, err)
	explain("public category tree")
	if len(tree) != 2 || tree[0].ID != leaf.ID || tree[1].ID != root.ID {
		t.Fatalf("public tree: %+v", tree)
	}
	detail, err := r.GetPublicProductDetails(ctx, visible)
	must(t, err)
	explain("public detail")
	if len(detail.Images) != 1 || detail.Images[0].ImageID != ready || len(detail.Categories) != 2 ||
		len(detail.Categories[0].Path) != 2 || detail.Categories[0].Path[0].ID != root.ID {
		t.Fatalf("public detail: %+v", detail)
	}
	if _, err = r.GetPublicProductDetails(ctx, invalid); !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("hidden details: %v", err)
	}
	admin, err := r.GetAdminProductDetails(ctx, visible)
	must(t, err)
	if !admin.Visible || len(admin.Categories) != 3 || len(admin.Images) != 2 {
		t.Fatalf("admin details: %+v", admin)
	}
	page, err = r.ListAdminProducts(ctx, domain.ListFilter{CategoryID: &hidden.ID, Limit: 20}, nil)
	must(t, err)
	explain("admin list")
	if len(page.Items) != 2 || len(page.Items[0].Categories) == 0 {
		t.Fatalf("admin hidden category listing: %+v", page)
	}
	off := false
	page, err = r.ListAdminProducts(ctx, domain.ListFilter{Search: "Query", Limit: 20}, &off)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].IsActive || page.Items[0].Visible {
		t.Fatalf("admin inactive listing: %+v", page)
	}
}
