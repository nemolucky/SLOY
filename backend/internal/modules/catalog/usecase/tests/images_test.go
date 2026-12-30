package usecase_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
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

type observedCatalogRepo struct {
	usecase.Repository
	pool *pgxpool.Pool
	pid  chan<- int32
}

func (r observedCatalogRepo) SetReadCommitted(ctx context.Context) error {
	if err := r.Repository.SetReadCommitted(ctx); err != nil {
		return err
	}
	return announcePID(ctx, r.pool, r.pid)
}

type observedImagesRepo struct {
	imageusecase.ImageRepository
	pool *pgxpool.Pool
	pid  chan<- int32
}

func (r observedImagesRepo) SetReadCommitted(ctx context.Context) error {
	if err := r.ImageRepository.SetReadCommitted(ctx); err != nil {
		return err
	}
	return announcePID(ctx, r.pool, r.pid)
}

func announcePID(ctx context.Context, pool *pgxpool.Pool, out chan<- int32) error {
	db, err := postgres.Executor(ctx, pool)
	if err != nil {
		return err
	}
	var pid int32
	if err := db.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		return err
	}
	out <- pid
	return nil
}

func waitForBlock(ctx context.Context, pool *pgxpool.Pool, pid int32) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		var blocked bool
		if err := pool.QueryRow(ctx, "SELECT cardinality(pg_blocking_pids($1)) > 0", pid).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func TestCatalogImagesPostgres(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for real PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool := testutil.DisposablePostgres(t, ctx)
	repo, ir := repository.NewPostgres(pool), imagerepo.NewPostgres(pool)
	tx := postgres.NewRootTxManager(pool)
	img := imageusecase.New(ir, nil, nil, tx)
	catalog := usecase.New(repo, tx, img)
	var owner uuid.UUID
	must(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts(email) VALUES ('image-protocol@example.test') RETURNING id").Scan(&owner))
	createImage := func(t *testing.T, v imagedomain.Visibility, ready bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		_, err := ir.CreatePending(ctx, id, owner, id.String(), v)
		must(t, err)
		if ready {
			_, err = ir.MarkReady(ctx, id, "image/png", 42)
			must(t, err)
		}
		return id
	}
	ready := func(t *testing.T) uuid.UUID { return createImage(t, imagedomain.VisibilityPublic, true) }
	product := func(t *testing.T, ids ...uuid.UUID) domain.ProductDetails {
		t.Helper()
		p, err := catalog.CreateProduct(ctx, usecase.CreateProductInput{Title: "Image protocol", Price: 100, Unit: domain.UnitPiece, ImageIDs: ids})
		must(t, err)
		return p
	}
	patch := func(ctx context.Context, u *usecase.UseCase, p uuid.UUID, ids ...uuid.UUID) error {
		_, err := u.UpdateProduct(ctx, p, usecase.UpdateProductInput{ImageIDs: value(ids)})
		return err
	}
	assertGallery := func(t *testing.T, p uuid.UUID, ids ...uuid.UUID) {
		t.Helper()
		g, err := repo.ProductGallery(ctx, p)
		must(t, err)
		if len(g) != len(ids) {
			t.Fatalf("gallery %v, want %v", g, ids)
		}
		for i, item := range g {
			if item.ImageID != ids[i] || item.SortOrder != int32(i) {
				t.Fatalf("gallery %v, want %v", g, ids)
			}
		}
	}

	t.Run("attachment validation reorder timestamps and activation", func(t *testing.T) {
		a, b := ready(t), ready(t)
		pending := createImage(t, imagedomain.VisibilityPublic, false)
		private := createImage(t, imagedomain.VisibilityPrivate, true)
		p := product(t, a, b)
		for _, tc := range []struct {
			id  uuid.UUID
			err error
		}{
			{pending, imagedomain.ErrImageNotReady}, {private, imagedomain.ErrImageNotFound}, {uuid.New(), imagedomain.ErrImageNotFound},
		} {
			_, err := catalog.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{Price: value(int64(500)), ImageIDs: value([]uuid.UUID{tc.id})})
			want(t, err, tc.err)
			assertGallery(t, p.ID, a, b)
		}
		same, err := catalog.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{ImageIDs: value([]uuid.UUID{a, b})})
		must(t, err)
		if !same.UpdatedAt.Equal(p.UpdatedAt) || same.Price != p.Price {
			t.Fatal("failed or unchanged patch modified product")
		}
		reordered, err := catalog.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{ImageIDs: value([]uuid.UUID{b, a})})
		must(t, err)
		if !reordered.UpdatedAt.After(same.UpdatedAt) {
			t.Fatal("reorder did not update timestamp")
		}
		assertGallery(t, p.ID, b, a)
		c, err := catalog.CreateCategory(ctx, usecase.CreateCategoryInput{Title: "Images"})
		must(t, err)
		_, err = catalog.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{
			IsActive: value(true), CategoryIDs: value([]uuid.UUID{c.ID}), ImageIDs: value([]uuid.UUID{a}),
		})
		must(t, err)
		want(t, patch(ctx, catalog, p.ID), usecase.ErrPublicationRequirements)
		_, err = catalog.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{
			IsActive: value(false), CategoryIDs: value([]uuid.UUID{}), ImageIDs: value([]uuid.UUID{}),
		})
		must(t, err)
		assertGallery(t, p.ID)
		must(t, catalog.DeleteAdminImage(ctx, a))
		must(t, catalog.DeleteAdminImage(ctx, a))
		want(t, patch(ctx, catalog, p.ID, a), imagedomain.ErrImageNotReady)
		want(t, catalog.DeleteAdminImage(ctx, private), imagedomain.ErrImageNotFound)
		want(t, catalog.DeleteAdminImage(ctx, pending), imagedomain.ErrImageNotReady)
	})

	for _, tc := range []struct {
		name                              string
		attachFirst, rollback, cancelWait bool
	}{
		{name: "attach wins", attachFirst: true},
		{name: "delete wins"},
		{name: "attach rolls back", attachFirst: true, rollback: true},
		{name: "delete rolls back", rollback: true},
		{name: "waiting attach cancels", cancelWait: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, p := ready(t), product(t)
			pid := make(chan int32, 1)
			result := make(chan error, 1)
			aborted := errors.New("injected rollback")
			waitingImages := imageusecase.New(observedImagesRepo{ir, pool, pid}, nil, nil, tx)
			waitingCatalog := usecase.New(observedCatalogRepo{repo, pool, pid}, tx, img)
			waiterCtx, cancelWait := context.WithCancel(ctx)
			defer cancelWait()
			ownerErr := tx.WithTx(ctx, func(ctx context.Context) error {
				if tc.attachFirst {
					if _, err := repo.GetProductForUpdate(ctx, p.ID); err != nil {
						return err
					}
					if err := img.LockPublicAttachments(ctx, []uuid.UUID{id}, []uuid.UUID{id}); err != nil {
						return err
					}
					if err := repo.ReplaceProductGallery(ctx, p.ID, []uuid.UUID{id}); err != nil {
						return err
					}
					go func() { result <- waitingImages.DeletePublicReady(waiterCtx, id) }()
				} else {
					if _, err := ir.LockImages(ctx, []uuid.UUID{id}); err != nil {
						return err
					}
					if err := ir.MarkUnreferencedReadyDeleted(ctx, id); err != nil {
						return err
					}
					go func() { result <- patch(waiterCtx, waitingCatalog, p.ID, id) }()
				}
				select {
				case backend := <-pid:
					if err := waitForBlock(ctx, pool, backend); err != nil {
						return err
					}
				case <-ctx.Done():
					return ctx.Err()
				}
				if tc.cancelWait {
					cancelWait()
					return <-result
				}
				if tc.rollback {
					return aborted
				}
				return nil
			})
			if tc.cancelWait {
				want(t, ownerErr, context.Canceled)
				must(t, patch(ctx, catalog, p.ID, id))
				assertGallery(t, p.ID, id)
				return
			}
			if tc.rollback {
				want(t, ownerErr, aborted)
			} else {
				must(t, ownerErr)
			}
			err := <-result
			switch {
			case tc.attachFirst && !tc.rollback:
				want(t, err, imagedomain.ErrImageReferenced)
				assertGallery(t, p.ID, id)
			case !tc.attachFirst && !tc.rollback:
				want(t, err, imagedomain.ErrImageNotReady)
				assertGallery(t, p.ID)
			default:
				must(t, err)
			}
			stored, err := ir.GetByID(ctx, id)
			must(t, err)
			if (tc.attachFirst != tc.rollback) != (stored.Status == imagedomain.StatusReady) {
				t.Fatalf("image after overlap: %s", stored.Status)
			}
		})
	}

	t.Run("concurrent replacement reuse and reverse UUID order", func(t *testing.T) {
		a, b, c := ready(t), ready(t), ready(t)
		p, q := product(t), product(t)
		overlap := func(first, second func() error) {
			t.Helper()
			start := make(chan struct{})
			results := make(chan error, 2)
			go func() { <-start; results <- first() }()
			go func() { <-start; results <- second() }()
			close(start)
			must(t, <-results)
			must(t, <-results)
		}
		overlap(func() error { return patch(ctx, catalog, p.ID, a, b) }, func() error { return patch(ctx, catalog, q.ID, b, a) })
		assertGallery(t, p.ID, a, b)
		assertGallery(t, q.ID, b, a)
		overlap(func() error { return patch(ctx, catalog, p.ID, b, c) }, func() error { return patch(ctx, catalog, p.ID, c, a) })
		gallery, err := repo.ProductGallery(ctx, p.ID)
		must(t, err)
		ids := make([]uuid.UUID, 0, len(gallery))
		for _, i := range gallery {
			ids = append(ids, i.ImageID)
		}
		if !slices.Equal(ids, []uuid.UUID{b, c}) && !slices.Equal(ids, []uuid.UUID{c, a}) {
			t.Fatalf("mixed gallery: %v", gallery)
		}
		must(t, patch(ctx, catalog, p.ID))
		assertGallery(t, q.ID, b, a)
		want(t, img.DeletePublicReady(ctx, a), imagedomain.ErrImageReferenced)
	})

	t.Run("category mutation precedes activation", func(t *testing.T) {
		id := ready(t)
		c, err := catalog.CreateCategory(ctx, usecase.CreateCategoryInput{Title: "Activation lock"})
		must(t, err)
		p, err := catalog.CreateProduct(ctx, usecase.CreateProductInput{
			Title: "Activation lock", Price: 100, Unit: domain.UnitPiece, CategoryIDs: []uuid.UUID{c.ID}, ImageIDs: []uuid.UUID{id},
		})
		must(t, err)
		pid := make(chan int32, 1)
		result := make(chan error, 1)
		waiter := usecase.New(observedCatalogRepo{repo, pool, pid}, tx, img)
		err = tx.WithTx(ctx, func(ctxTx context.Context) error {
			if err := repo.LockCategoryTree(ctxTx); err != nil {
				return err
			}
			category, err := repo.GetCategory(ctxTx, c.ID)
			if err != nil {
				return err
			}
			category.IsActive = false
			if _, err = repo.UpdateCategory(ctxTx, category); err != nil {
				return err
			}
			go func() {
				_, err := waiter.UpdateProduct(ctx, p.ID, usecase.UpdateProductInput{IsActive: value(true)})
				result <- err
			}()
			select {
			case backend := <-pid:
				return waitForBlock(ctx, pool, backend)
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		must(t, err)
		want(t, <-result, usecase.ErrPublicationRequirements)
		stored, err := catalog.GetAdminProduct(ctx, p.ID)
		must(t, err)
		if stored.IsActive {
			t.Fatal("activated against a deactivated category")
		}
	})

	t.Run("reverse input locks smallest UUID first", func(t *testing.T) {
		low, high := ready(t), ready(t)
		if bytes.Compare(low[:], high[:]) > 0 {
			low, high = high, low
		}
		started := make(chan int32, 1)
		result := make(chan error, 1)
		err := tx.WithTx(ctx, func(ownerCtx context.Context) error {
			if _, err := ir.LockImages(ownerCtx, []uuid.UUID{low}); err != nil {
				return err
			}
			go func() {
				result <- tx.WithTx(ctx, func(waiterCtx context.Context) error {
					if err := announcePID(waiterCtx, pool, started); err != nil {
						return err
					}
					_, err := ir.LockImages(waiterCtx, []uuid.UUID{high, low})
					return err
				})
			}()
			select {
			case pid := <-started:
				if err := waitForBlock(ctx, pool, pid); err != nil {
					return err
				}
			case <-ctx.Done():
				return ctx.Err()
			}
			probe, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			return tx.WithTx(probe, func(ctx context.Context) error {
				_, err := ir.LockImages(ctx, []uuid.UUID{high})
				return err
			})
		})
		must(t, err)
		must(t, <-result)
	})

	t.Run("Chat references listing and detach", func(t *testing.T) {
		id := ready(t)
		p := product(t, id)
		var message uuid.UUID
		must(t, pool.QueryRow(ctx, `WITH o AS (
   INSERT INTO orders.orders(user_id,order_number,type,recipient_name,recipient_phone,description,idempotency_key,request_hash)
   VALUES ($1,'image-protocol-order','custom','Name','Phone','Description',uuidv7(),'hash') RETURNING id
  ), c AS (INSERT INTO chat.chats(order_id) SELECT id FROM o RETURNING id)
  INSERT INTO chat.messages(chat_id,sender_id,content,client_message_id)
  SELECT id,$1,'Fixture',uuidv7() FROM c RETURNING id`, owner).Scan(&message))
		// SQL fixture exercises reference detection only. There is no Chat writer yet.
		_, err := pool.Exec(ctx, "INSERT INTO chat.message_attachments(message_id,image_id) VALUES ($1,$2)", message, id)
		must(t, err)
		want(t, img.DeletePublicReady(ctx, id), imagedomain.ErrImageReferenced)
		must(t, patch(ctx, catalog, p.ID))
		want(t, img.DeletePublicReady(ctx, id), imagedomain.ErrImageReferenced)
		all, err := catalog.ListAdminImages(ctx, false, 0, pointer(100))
		must(t, err)
		unused, err := catalog.ListAdminImages(ctx, true, 0, pointer(100))
		must(t, err)
		if !slices.ContainsFunc(all.Items, func(item imagedomain.PublicImageEntry) bool { return item.ID == id && item.IsReferenced }) ||
			slices.ContainsFunc(unused.Items, func(item imagedomain.PublicImageEntry) bool { return item.ID == id }) {
			t.Fatal("list ignored Chat reference")
		}
		_, err = pool.Exec(ctx, "DELETE FROM chat.message_attachments WHERE message_id=$1 AND image_id=$2", message, id)
		must(t, err)
		must(t, img.DeletePublicReady(ctx, id))
	})

	t.Run("lock requires owned transaction", func(t *testing.T) {
		want(t, img.LockPublicAttachments(ctx, nil, nil), postgres.ErrTransactionRequired)
		other, err := pgxpool.NewWithConfig(ctx, pool.Config())
		must(t, err)
		defer other.Close()
		err = postgres.NewRootTxManager(other).WithTx(ctx, func(ctx context.Context) error {
			return img.LockPublicAttachments(ctx, nil, nil)
		})
		want(t, err, postgres.ErrTxPoolMismatch)
	})
}
