package usecase_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	imagedomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	imagerepo "github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	imageusecase "github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func value[T any](x T) usecase.Field[T] { return usecase.Field[T]{Present: true, Value: &x} }
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func want(t *testing.T, err, expected error) {
	t.Helper()
	if !errors.Is(err, expected) {
		t.Fatalf("got %v, want %v", err, expected)
	}
}

type statementCount int

func (c *statementCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	(*c)++
	return ctx
}

func (*statementCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestCatalogUseCasePostgres(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for real PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool := testutil.DisposablePostgres(t, ctx)
	repo := repository.NewPostgres(pool)
	tx := postgres.NewRootTxManager(pool)
	images := imageusecase.New(imagerepo.NewPostgres(pool), nil, nil, tx)
	u := usecase.New(repo, tx, images)
	category := func(t *testing.T, name string, parent *uuid.UUID) *usecase.CategoryNode {
		t.Helper()
		c, err := u.CreateCategory(ctx, usecase.CreateCategoryInput{Title: name, ParentID: parent})
		must(t, err)
		return c
	}
	product := func(t *testing.T, in usecase.CreateProductInput) domain.ProductDetails {
		t.Helper()
		if in.Title == "" {
			in.Title = "Cake"
		}
		in.Price = 100
		in.Unit = domain.UnitPiece
		p, err := u.CreateProduct(ctx, in)
		must(t, err)
		return p
	}

	t.Run("repair historical nutrition", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			fat     any
			update  usecase.UpdateProductInput
			reject  bool
			protein *int32
		}{
			{"clear whole row", nil, usecase.UpdateProductInput{Nutrition: usecase.Field[usecase.NutritionUpdate]{Present: true}}, false, nil},
			{"clear offending field", nil, usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Protein: usecase.Field[int32]{Present: true}})}, false, nil},
			{"set valid replacement", "102.00", usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Protein: value(int32(0)), Fat: value(int32(250))})}, false, pointer(int32(0))},
			{"repair one field", nil, usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Protein: value(int32(520))})}, false, pointer(int32(520))},
			{"unrepaired fat", "102.00", usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Protein: value(int32(520))})}, true, nil},
			{"unrelated scalar", nil, usecase.UpdateProductInput{Price: value(int64(500))}, true, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p := product(t, usecase.CreateProductInput{Title: "Historical nutrition"})
				_, err := pool.Exec(ctx, `INSERT INTO catalog.nutrition_facts(product_id,protein,fat) VALUES ($1,101.00,$2::text::numeric)`, p.ID, tc.fat)
				must(t, err)
				_, err = u.GetAdminProduct(ctx, p.ID)
				want(t, err, repository.ErrInvalidNumeric)
				got, err := u.UpdateProduct(ctx, p.ID, tc.update)
				if tc.reject {
					want(t, err, domain.ErrInvalidNutrition)
					var amount string
					var at time.Time
					var price int64
					must(t, pool.QueryRow(ctx, `SELECT p.price,p.updated_at,n.protein::text FROM catalog.products p
					 JOIN catalog.nutrition_facts n ON n.product_id=p.id WHERE p.id=$1`, p.ID).Scan(&price, &at, &amount))
					if price != p.Price || !at.Equal(p.UpdatedAt) || amount != "101.00" {
						t.Fatal("rejected repair changed stored state")
					}
					return
				}
				must(t, err)
				if !got.UpdatedAt.After(p.UpdatedAt) {
					t.Fatal("repair did not update timestamp")
				}
				if tc.protein == nil {
					var exists bool
					must(t, pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM catalog.nutrition_facts WHERE product_id=$1)", p.ID).Scan(&exists))
					if got.Nutrition != nil || exists {
						t.Fatal("repair retained empty row")
					}
				} else if got.Nutrition == nil || got.Nutrition.Protein == nil || *got.Nutrition.Protein != *tc.protein {
					t.Fatalf("unexpected repaired nutrition: %+v", got.Nutrition)
				}
				noOp, err := u.UpdateProduct(ctx, p.ID, tc.update)
				must(t, err)
				if !noOp.UpdatedAt.Equal(got.UpdatedAt) {
					t.Fatal("no-op repair changed timestamp")
				}
			})
		}
		t.Run("rollback after deleting legacy row", func(t *testing.T) {
			p := product(t, usecase.CreateProductInput{Title: "Historical nutrition rollback"})
			_, err := pool.Exec(ctx, "INSERT INTO catalog.nutrition_facts(product_id,protein) VALUES ($1,101.00)", p.ID)
			must(t, err)
			failure := errors.New("rollback after repair")
			failing := usecase.New(writeFault{Repository: repo, failAt: "timestamp", failure: failure}, tx, images)
			_, err = failing.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{Nutrition: usecase.Field[usecase.NutritionUpdate]{Present: true}})
			want(t, err, failure)
			var protein string
			var at time.Time
			must(t, pool.QueryRow(ctx, `SELECT p.updated_at,n.protein::text FROM catalog.products p
			 JOIN catalog.nutrition_facts n ON n.product_id=p.id WHERE p.id=$1`, p.ID).Scan(&at, &protein))
			if protein != "101.00" || !at.Equal(p.UpdatedAt) {
				t.Fatal("rollback did not restore row")
			}
		})
	})

	t.Run("repair SQL statement budget", func(t *testing.T) {
		p := product(t, usecase.CreateProductInput{Title: "Nutrition statement budget"})
		_, err := pool.Exec(ctx, "INSERT INTO catalog.nutrition_facts(product_id,protein) VALUES ($1,101.00)", p.ID)
		must(t, err)
		cfg := pool.Config()
		cfg.MaxConns = 1
		var statements statementCount
		cfg.ConnConfig.Tracer = &statements
		traced, err := pgxpool.NewWithConfig(ctx, cfg)
		must(t, err)
		defer traced.Close()
		must(t, traced.Ping(ctx))
		service := usecase.New(repository.NewPostgres(traced), postgres.NewRootTxManager(traced), nil)
		patch := usecase.UpdateProductInput{Nutrition: usecase.Field[usecase.NutritionUpdate]{Present: true}}
		for _, expected := range []int{8, 5} {
			before := statements
			_, err := service.UpdateProduct(ctx, p.ID, patch)
			must(t, err)
			if got := int(statements - before); got != expected {
				t.Fatalf("repair/no-op SQL statements = %d, want %d", got, expected)
			}
		}
	})

	t.Run("category rules and rollback", func(t *testing.T) {
		root := category(t, "Top", nil)
		child := category(t, "Child", &root.ID)
		leaf := category(t, "Leaf", &child.ID)
		if root.ParentID != nil || !root.IsActive || !leaf.EffectiveActive {
			t.Fatal("unexpected category state")
		}
		_, err := u.CreateCategory(ctx, usecase.CreateCategoryInput{Title: "Fourth", ParentID: &leaf.ID})
		want(t, err, usecase.ErrCategoryDepthExceeded)
		missing := uuid.New()
		_, err = u.CreateCategory(ctx, usecase.CreateCategoryInput{Title: "Missing", ParentID: &missing})
		want(t, err, domain.ErrInvalidParent)
		_, err = u.UpdateCategory(ctx, missing, usecase.UpdateCategoryInput{Title: value("Missing")})
		want(t, err, domain.ErrCategoryNotFound)
		_, err = u.UpdateCategory(ctx, root.ID, usecase.UpdateCategoryInput{Title: value("Must roll back"), ParentID: value(leaf.ID)})
		want(t, err, usecase.ErrCategoryCycle)
		_, err = u.UpdateCategory(ctx, root.ID, usecase.UpdateCategoryInput{ParentID: value(root.ID)})
		want(t, err, usecase.ErrCategoryCycle)
		other := category(t, "Other", nil)
		otherChild := category(t, "Other child", &other.ID)
		_, err = u.UpdateCategory(ctx, child.ID, usecase.UpdateCategoryInput{ParentID: value(otherChild.ID)})
		want(t, err, usecase.ErrCategoryDepthExceeded)
		moved, err := u.UpdateCategory(ctx, child.ID, usecase.UpdateCategoryInput{Title: value("Renamed"), ParentID: value(other.ID)})
		must(t, err)
		if moved.Title != "Renamed" || len(moved.Children) != 1 || moved.Children[0].ID != leaf.ID {
			t.Fatalf("subtree move: %+v", moved)
		}
		moved, err = u.UpdateCategory(ctx, child.ID, usecase.UpdateCategoryInput{ParentID: usecase.Field[uuid.UUID]{Present: true}})
		must(t, err)
		if moved.ParentID != nil {
			t.Fatal("expected root")
		}
		_, err = u.UpdateCategory(ctx, leaf.ID, usecase.UpdateCategoryInput{IsActive: value(false)})
		must(t, err)
		_, err = u.UpdateCategory(ctx, child.ID, usecase.UpdateCategoryInput{IsActive: value(false)})
		must(t, err)
		moved, err = u.UpdateCategory(ctx, child.ID, usecase.UpdateCategoryInput{IsActive: value(true)})
		must(t, err)
		if moved.Children[0].IsActive || moved.Children[0].EffectiveActive {
			t.Fatal("reactivation changed child's local flag")
		}
		stored, err := repo.GetCategory(ctx, root.ID)
		must(t, err)
		if stored.Title != "Top" {
			t.Fatal("failed move renamed root")
		}
	})

	t.Run("product mutation and publication gate", func(t *testing.T) {
		c := category(t, "Product category", nil)
		d := category(t, "Alternative", nil)
		description := "Description"
		weight, kcal, protein := int32(700), int32(32050), int32(520)
		p := product(t, usecase.CreateProductInput{Description: &description, WeightGrams: &weight, CategoryIDs: []uuid.UUID{c.ID},
			Nutrition: &domain.Nutrition{Calories: &kcal, Protein: &protein}})
		if p.IsActive || p.Visible || p.Nutrition == nil || len(p.Categories) != 1 {
			t.Fatalf("create: %+v", p)
		}
		updated, err := u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{
			Description: usecase.Field[string]{Present: true}, WeightGrams: usecase.Field[int32]{Present: true},
			Nutrition:   value(usecase.NutritionUpdate{Calories: value(int32(0)), Protein: usecase.Field[int32]{Present: true}}),
			CategoryIDs: value([]uuid.UUID{d.ID}),
		})
		must(t, err)
		if updated.Description != nil || updated.WeightGrams != nil || updated.Nutrition == nil || updated.Nutrition.Calories == nil ||
			*updated.Nutrition.Calories != 0 || updated.Nutrition.Protein != nil || len(updated.Categories) != 1 || updated.Categories[0].ID != d.ID ||
			!updated.UpdatedAt.After(p.UpdatedAt) {
			t.Fatalf("patch: %+v", updated)
		}
		updated, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Calories: usecase.Field[int32]{Present: true}})})
		must(t, err)
		if updated.Nutrition != nil {
			t.Fatal("all-null nutrition remained")
		}
		noChange, err := u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{Price: value(updated.Price)})
		must(t, err)
		if !noChange.UpdatedAt.Equal(updated.UpdatedAt) {
			t.Fatal("no-op changed timestamp")
		}
		_, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{uuid.New()}), Price: value(int64(300))})
		want(t, err, usecase.ErrInvalidMembership)
		_, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{IsActive: value(true)})
		want(t, err, usecase.ErrPublicationRequirements)
		stored, err := u.GetAdminProduct(ctx, p.ID)
		must(t, err)
		if stored.Price != 100 || len(stored.Categories) != 1 {
			t.Fatal("rejected mutation persisted partial fields")
		}

		var owner, image uuid.UUID
		must(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts(email) VALUES ('catalog-usecase@example.test') RETURNING id").Scan(&owner))
		must(t, pool.QueryRow(ctx, `INSERT INTO media.images(uploaded_by,object_key,content_type,size_bytes,visibility,status,upload_completed)
		 VALUES ($1,'usecase-fixture','image/jpeg',100,'public','ready',true) RETURNING id`, owner).Scan(&image))
		reused := product(t, usecase.CreateProductInput{ImageIDs: []uuid.UUID{image}})
		if len(reused.Images) != 1 || reused.IsActive {
			t.Fatalf("create with reusable gallery: %+v", reused)
		}
		_, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{IsActive: value(true), ImageIDs: value([]uuid.UUID{image})})
		must(t, err)
		want(t, images.DeletePublicReady(ctx, image), imagedomain.ErrImageReferenced)
		page, err := u.ListPublicProducts(ctx, usecase.ProductListFilter{Limit: pointer(1)})
		must(t, err)
		if len(page.Items) != 1 || page.Items[0].ID != p.ID || page.HasMore {
			t.Fatalf("public page: %+v", page)
		}
		tree, err := u.ListPublicCategories(ctx)
		must(t, err)
		if len(tree) != 1 || tree[0].ID != d.ID {
			t.Fatalf("public tree: %+v", tree)
		}
		_, err = u.UpdateCategory(ctx, d.ID, usecase.UpdateCategoryInput{IsActive: value(false)})
		must(t, err)
		_, err = u.GetPublicProduct(ctx, p.ID)
		want(t, err, domain.ErrProductNotFound)
		hidden, err := u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{Price: value(int64(250))})
		must(t, err)
		if hidden.Price != 250 || !hidden.IsActive || hidden.Visible {
			t.Fatalf("hidden active update: %+v", hidden)
		}
		_, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{d.ID})})
		want(t, err, usecase.ErrPublicationRequirements)
		active, err := u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{d.ID, c.ID})})
		must(t, err)
		if !active.Visible {
			t.Fatal("visible alternative category not used")
		}
	})

	t.Run("two writers preserve tree and product changes", func(t *testing.T) {
		a, b := category(t, "A", nil), category(t, "B", nil)
		first, second := parallel(
			func() error {
				_, err := u.UpdateCategory(ctx, a.ID, usecase.UpdateCategoryInput{ParentID: value(b.ID)})
				return err
			},
			func() error {
				_, err := u.UpdateCategory(ctx, b.ID, usecase.UpdateCategoryInput{ParentID: value(a.ID)})
				return err
			},
		)
		oneSuccess(t, first, second, usecase.ErrCategoryCycle)

		sub := category(t, "Subtree", nil)
		category(t, "Subtree child", &sub.ID)
		parent, upper := category(t, "Target", nil), category(t, "Upper", nil)
		first, second = parallel(
			func() error {
				_, err := u.UpdateCategory(ctx, sub.ID, usecase.UpdateCategoryInput{ParentID: value(parent.ID)})
				return err
			},
			func() error {
				_, err := u.UpdateCategory(ctx, parent.ID, usecase.UpdateCategoryInput{ParentID: value(upper.ID)})
				return err
			},
		)
		oneSuccess(t, first, second, usecase.ErrCategoryDepthExceeded)
		_, err := u.ListAdminCategories(ctx)
		must(t, err)

		p := product(t, usecase.CreateProductInput{Title: "Concurrent"})
		startPatch := func(in usecase.UpdateProductInput) func() error {
			return func() error { _, err := u.UpdateProduct(ctx, p.ID, in); return err }
		}
		first, second = parallel(startPatch(usecase.UpdateProductInput{Price: value(int64(500))}), startPatch(usecase.UpdateProductInput{Description: value("New")}))
		must(t, first)
		must(t, second)
		first, second = parallel(
			startPatch(usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Calories: value(int32(100))})}),
			startPatch(usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Fat: value(int32(50))})}),
		)
		must(t, first)
		must(t, second)
		got, err := u.GetAdminProduct(ctx, p.ID)
		must(t, err)
		if got.Price != 500 || got.Description == nil || *got.Description != "New" || got.Nutrition == nil ||
			got.Nutrition.Calories == nil || *got.Nutrition.Calories != 100 || got.Nutrition.Fat == nil || *got.Nutrition.Fat != 50 {
			t.Fatalf("lost update: %+v", got)
		}
	})

	t.Run("category lock orders membership and cancellation", func(t *testing.T) {
		target := category(t, "Concurrent category", nil)
		p := product(t, usecase.CreateProductInput{Title: "Membership race"})
		_, err := pool.Exec(ctx, "UPDATE catalog.products SET is_active=true WHERE id=$1", p.ID)
		must(t, err)
		locked, release := make(chan struct{}), make(chan struct{})
		owner := make(chan error, 1)
		go func() {
			owner <- tx.WithTx(ctx, func(ctx context.Context) error {
				if err := repo.LockCategoryTree(ctx); err != nil {
					return err
				}
				close(locked)
				<-release
				actual := target.Category
				actual.IsActive = false
				_, err := repo.UpdateCategory(ctx, actual)
				return err
			})
		}()
		select {
		case <-locked:
		case err := <-owner:
			t.Fatalf("owner: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		func() {
			defer close(release)
			wait, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
			defer cancel()
			_, err := u.UpdateProduct(wait, p.ID, usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{target.ID})})
			want(t, err, context.DeadlineExceeded)
		}()
		must(t, <-owner)
		_, err = u.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{target.ID})})
		want(t, err, usecase.ErrPublicationRequirements)
	})
	t.Run("injected write failures roll back aggregate", func(t *testing.T) { testRollback(t, ctx, pool, repo, tx, u) })
}

func pointer[T any](x T) *T { return &x }

func parallel(first, second func() error) (error, error) {
	start := make(chan struct{})
	outA, outB := make(chan error, 1), make(chan error, 1)
	go func() { <-start; outA <- first() }()
	go func() { <-start; outB <- second() }()
	close(start)
	return <-outA, <-outB
}

func oneSuccess(t *testing.T, a, b, expected error) {
	t.Helper()
	if a == nil {
		want(t, b, expected)
		return
	}
	if b == nil {
		want(t, a, expected)
		return
	}
	t.Fatalf("expected one success; got %v and %v", a, b)
}

type writeFault struct {
	usecase.Repository
	failAt  string
	failure error
}

func (r writeFault) UpsertNutrition(ctx context.Context, id uuid.UUID, n domain.Nutrition) error {
	if r.failAt == "nutrition" {
		return r.failure
	}
	return r.Repository.UpsertNutrition(ctx, id, n)
}

func (r writeFault) ReplaceProductCategories(ctx context.Context, id uuid.UUID, ids []uuid.UUID) error {
	if r.failAt == "categories" {
		return r.failure
	}
	return r.Repository.ReplaceProductCategories(ctx, id, ids)
}

func (r writeFault) TouchProduct(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	if r.failAt == "timestamp" {
		return domain.Product{}, r.failure
	}
	return r.Repository.TouchProduct(ctx, id)
}

func (r writeFault) GetAdminProductDetails(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	p, err := r.Repository.GetAdminProductDetails(ctx, id)
	if err == nil && r.failAt == "read updated" && p.Price == 777 {
		return domain.ProductDetails{}, r.failure
	}
	return p, err
}

func testRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *repository.Postgres, tx *postgres.TxManager, u *usecase.UseCase) {
	failure := errors.New("injected catalog write failure")
	c, err := u.CreateCategory(ctx, usecase.CreateCategoryInput{Title: "Rollback category"})
	must(t, err)
	kcal := int32(100)
	broken := usecase.New(writeFault{Repository: repo, failAt: "categories", failure: failure}, tx, nil)
	_, err = broken.CreateProduct(ctx, usecase.CreateProductInput{Title: "Rollback create", Price: 1, Unit: domain.UnitPiece,
		CategoryIDs: []uuid.UUID{c.ID}, Nutrition: &domain.Nutrition{Calories: &kcal}})
	want(t, err, failure)
	var exists bool
	must(t, pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM catalog.products WHERE title='Rollback create')").Scan(&exists))
	if exists {
		t.Fatal("product remained after failure of a child write")
	}
	p, err := u.CreateProduct(ctx, usecase.CreateProductInput{Title: "Rollback update", Price: 1, Unit: domain.UnitPiece})
	must(t, err)
	for _, tc := range []struct {
		name  string
		input usecase.UpdateProductInput
	}{
		{"nutrition", usecase.UpdateProductInput{Price: value(int64(777)), Nutrition: value(usecase.NutritionUpdate{Calories: value(kcal)})}},
		{"categories", usecase.UpdateProductInput{CategoryIDs: value([]uuid.UUID{c.ID}), Nutrition: value(usecase.NutritionUpdate{Calories: value(kcal)})}},
		{"timestamp", usecase.UpdateProductInput{Nutrition: value(usecase.NutritionUpdate{Calories: value(kcal)})}},
		{"read updated", usecase.UpdateProductInput{Price: value(int64(777)), Nutrition: value(usecase.NutritionUpdate{Calories: value(kcal)})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failing := usecase.New(writeFault{Repository: repo, failAt: tc.name, failure: failure}, tx, nil)
			result, err := failing.UpdateProduct(ctx, p.ID, tc.input)
			want(t, err, failure)
			if result.ID != uuid.Nil {
				t.Fatal("failure returned an aggregate")
			}
			stored, err := u.GetAdminProduct(ctx, p.ID)
			must(t, err)
			if stored.Price != p.Price || stored.Nutrition != nil || len(stored.Categories) != 0 || !stored.UpdatedAt.Equal(p.UpdatedAt) {
				t.Fatalf("partial update: %+v", stored)
			}
		})
	}
}
