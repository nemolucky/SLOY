package repository_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func wantSQL(t *testing.T, err error, code, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code || pgErr.ConstraintName != constraint {
		t.Fatalf("expected %s (%s), got %v", constraint, code, err)
	}
}

func TestImagesPostgres(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 for disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	pool := testutil.DisposablePostgres(t, ctx)
	repo := repository.NewPostgres(pool)
	var uploader uuid.UUID
	must(t, pool.QueryRow(ctx, "INSERT INTO auth.accounts (email) VALUES ('images@example.test') RETURNING id").Scan(&uploader))
	create := func(t *testing.T) *domain.Image {
		t.Helper()
		id := uuid.New()
		image, err := repo.CreatePending(ctx, id, uploader, "images/"+id.String(), domain.VisibilityPrivate)
		must(t, err)
		return image
	}
	get := func(t *testing.T, id uuid.UUID) *domain.Image {
		t.Helper()
		image, err := repo.GetByID(ctx, id)
		must(t, err)
		return image
	}

	// Fixture-only transition for states that deliberately bypass lifecycle policy.
	forceDeleted := func(ctx context.Context, id uuid.UUID) (*domain.Image, error) {
		db, err := postgres.Executor(ctx, pool)
		if err != nil {
			return nil, err
		}
		_, err = db.Exec(ctx, `UPDATE media.images SET status='deleted', updated_at=statement_timestamp(),
   deleted_at=statement_timestamp() WHERE id=$1 AND status IN ('pending','ready')`, id)
		if err != nil {
			return nil, err
		}
		return repo.GetByID(ctx, id)
	}

	t.Run("pending, scan and database constraints", func(t *testing.T) {
		image := create(t)
		if image.ID == uuid.Nil || image.UploadedBy != uploader || image.ObjectKey != "images/"+image.ID.String() ||
			image.Visibility != domain.VisibilityPrivate || image.Status != domain.StatusPending || image.ContentType != nil || image.SizeBytes != nil ||
			image.CreatedAt.IsZero() || !image.CreatedAt.Equal(image.UpdatedAt) || !reflect.DeepEqual(image, get(t, image.ID)) {
			t.Fatalf("unexpected pending record: %+v", image)
		}
		id := uuid.New()
		_, err := repo.GetByID(ctx, id)
		wantError(t, err, domain.ErrImageNotFound)
		_, err = repo.MarkReady(ctx, id, "image/png", 1)
		wantError(t, err, domain.ErrImageNotFound)
		_, _, err = repo.MarkPendingDeleted(ctx, id)
		wantError(t, err, domain.ErrImageNotFound)
		_, err = repo.CreatePending(ctx, id, uploader, image.ObjectKey, domain.VisibilityPublic)
		wantSQL(t, err, "23505", "images_object_key_uq")
		_, err = repo.CreatePending(ctx, id, uuid.New(), "images/missing-uploader", domain.VisibilityPublic)
		wantSQL(t, err, "23503", "images_uploaded_by_fk")
	})

	t.Run("incoming references restrict physical deletion", func(t *testing.T) {
		productImage, attachment := create(t), create(t)
		for _, image := range []*domain.Image{productImage, attachment} {
			_, err := repo.MarkReady(ctx, image.ID, "image/png", 1)
			must(t, err)
		}
		_, err := pool.Exec(ctx, `WITH product AS (
    INSERT INTO catalog.products(title,description,price,unit) VALUES ('Item','Description',1,'piece') RETURNING id
   ) INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$1 FROM product`, productImage.ID)
		must(t, err)
		var message uuid.UUID
		must(t, pool.QueryRow(ctx, `WITH new_order AS (
    INSERT INTO orders.orders(user_id,order_number,type,recipient_name,recipient_phone,description,idempotency_key,request_hash)
    VALUES ($1,'image-order','custom','Name','Phone','Description',uuidv7(),'hash') RETURNING id
   ), new_chat AS (
    INSERT INTO chat.chats(order_id) SELECT id FROM new_order RETURNING id
   )
   INSERT INTO chat.messages(chat_id,sender_id,content,client_message_id)
   SELECT id,$1,'Attachment',uuidv7() FROM new_chat RETURNING id`, uploader).Scan(&message))
		_, err = pool.Exec(ctx, "INSERT INTO chat.message_attachments(message_id,image_id) VALUES ($1,$2)", message, attachment.ID)
		must(t, err)
		for _, fixture := range []struct {
			image      *domain.Image
			constraint string
		}{
			{productImage, "product_images_image_id_fk"}, {attachment, "message_attachments_image_id_fk"},
		} {
			_, err = pool.Exec(ctx, "DELETE FROM media.images WHERE id=$1", fixture.image.ID)
			wantSQL(t, err, "23001", fixture.constraint)
			_, err = forceDeleted(ctx, fixture.image.ID)
			must(t, err)
			key, err := repo.CheckObjectCleanup(ctx, fixture.image.ID)
			must(t, err)
			if key != "" {
				t.Fatal("referenced image was authorized for cleanup")
			}
			changed, err := repo.ConfirmObjectDeleted(ctx, fixture.image.ID)
			must(t, err)
			if changed {
				t.Fatal("reference was ignored during confirmation")
			}
			_, err = pool.Exec(ctx, "UPDATE media.images SET object_deleted_at=deleted_at WHERE id=$1", fixture.image.ID)
			must(t, err)
			changed, err = repo.PurgeMetadata(ctx, fixture.image.ID, time.Now().Add(time.Hour))
			must(t, err)
			if changed {
				t.Fatal("referenced metadata was purged")
			}
		}
	})

	t.Run("lifecycle and idempotence", func(t *testing.T) {
		pending := create(t)
		_, err := repo.MarkReady(ctx, pending.ID, "image/webp", 1)
		wantError(t, err, domain.ErrInvalidImage)
		_, err = repo.MarkReady(ctx, pending.ID, "image/png", 0)
		wantError(t, err, domain.ErrInvalidImage)
		if !reflect.DeepEqual(pending, get(t, pending.ID)) {
			t.Fatal("invalid metadata mutated pending record")
		}
		ready, err := repo.MarkReady(ctx, pending.ID, "image/png", 42)
		must(t, err)
		if ready.Status != domain.StatusReady || ready.ContentType == nil || *ready.ContentType != "image/png" ||
			ready.SizeBytes == nil || *ready.SizeBytes != 42 || !ready.UpdatedAt.After(pending.UpdatedAt) ||
			!ready.CreatedAt.Equal(pending.CreatedAt) || !reflect.DeepEqual(ready, get(t, ready.ID)) {
			t.Fatalf("unexpected ready image: %+v", ready)
		}
		_, err = repo.MarkReady(ctx, ready.ID, "image/jpeg", 43)
		wantError(t, err, domain.ErrInvalidImageTransition)
		for _, original := range []*domain.Image{ready, create(t)} {
			deleted, err := forceDeleted(ctx, original.ID)
			must(t, err)
			want := *original
			want.Status = domain.StatusDeleted
			want.UpdatedAt = deleted.UpdatedAt
			want.DeletedAt = deleted.DeletedAt
			if deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(deleted.UpdatedAt) {
				t.Fatal("missing deletion timestamp")
			}
			if !deleted.UpdatedAt.After(original.UpdatedAt) || !reflect.DeepEqual(deleted, &want) {
				t.Fatalf("unexpected deleted image: %+v", deleted)
			}
			again, err := forceDeleted(ctx, original.ID)
			must(t, err)
			_, err = repo.MarkReady(ctx, original.ID, "image/png", 1)
			wantError(t, err, domain.ErrInvalidImageTransition)
			if !reflect.DeepEqual(again, deleted) || !reflect.DeepEqual(deleted, get(t, original.ID)) {
				t.Fatal("repeated delete or forbidden transition changed the row")
			}
		}
	})

	t.Run("concurrent transitions", func(t *testing.T) {
		for _, raceDelete := range []bool{false, true} {
			image := create(t)
			start := make(chan struct{})
			result := make(chan error, 2)
			go func() {
				<-start
				_, err := repo.MarkReady(ctx, image.ID, "image/png", 1)
				result <- err
			}()
			go func() {
				<-start
				var err error
				if raceDelete {
					_, _, err = repo.MarkPendingDeleted(ctx, image.ID)
				} else {
					_, err = repo.MarkReady(ctx, image.ID, "image/jpeg", 2)
				}
				result <- err
			}()
			close(start)
			first, second := <-result, <-result
			if first != nil {
				first, second = second, first
			}
			must(t, first)
			persisted := get(t, image.ID)
			if raceDelete {
				wantError(t, second, domain.ErrInvalidImageTransition)
				if persisted.Status != domain.StatusDeleted && persisted.Status != domain.StatusReady {
					t.Fatal("neither pending transition won")
				}
			} else {
				wantError(t, second, domain.ErrInvalidImageTransition)
				sizes := map[string]int64{"image/png": 1, "image/jpeg": 2}
				if persisted.Status != domain.StatusReady || persisted.ContentType == nil || persisted.SizeBytes == nil || sizes[*persisted.ContentType] != *persisted.SizeBytes {
					t.Fatal("ready metadata did not come from a single transition")
				}
			}
		}
	})

	t.Run("pending-only compensation races finalization", func(t *testing.T) {
		pending := create(t)
		type deletion struct {
			changed bool
			err     error
		}
		start := make(chan struct{})
		ready := make(chan error, 1)
		deleted := make(chan deletion, 1)
		go func() {
			<-start
			_, err := repo.MarkReady(ctx, pending.ID, "image/png", 1)
			ready <- err
		}()
		go func() {
			<-start
			_, changed, err := repo.MarkPendingDeleted(ctx, pending.ID)
			deleted <- deletion{changed, err}
		}()
		close(start)
		readyErr, deleteResult := <-ready, <-deleted
		stored := get(t, pending.ID)
		if readyErr == nil {
			wantError(t, deleteResult.err, domain.ErrInvalidImageTransition)
			if deleteResult.changed || stored.Status != domain.StatusReady {
				t.Fatal("compensation changed a ready image")
			}
			return
		}
		wantError(t, readyErr, domain.ErrInvalidImageTransition)
		must(t, deleteResult.err)
		if !deleteResult.changed || stored.Status != domain.StatusDeleted {
			t.Fatal("a confirmed deletion was resurrected")
		}
		again, changed, err := repo.MarkPendingDeleted(ctx, pending.ID)
		must(t, err)
		if changed || !reflect.DeepEqual(stored, again) {
			t.Fatal("repeated delete changed the row")
		}
	})

	t.Run("rollback", func(t *testing.T) {
		image := create(t)
		newID := uuid.New()
		rollback := errors.New("rollback")
		err := postgres.NewTxManager(pool).WithTx(ctx, func(txCtx context.Context) error {
			if _, err := repo.CreatePending(txCtx, newID, uploader, "images/rollback", domain.VisibilityPublic); err != nil {
				return err
			}
			if _, err := repo.MarkReady(txCtx, image.ID, "image/jpeg", 1); err != nil {
				return err
			}
			if _, err := forceDeleted(txCtx, image.ID); err != nil {
				return err
			}
			inside, err := repo.GetByID(txCtx, image.ID)
			if err != nil {
				return err
			}
			if inside.Status != domain.StatusDeleted {
				return errors.New("transaction did not see deletion")
			}
			return rollback
		})
		wantError(t, err, rollback)
		_, err = repo.GetByID(ctx, newID)
		wantError(t, err, domain.ErrImageNotFound)
		if !reflect.DeepEqual(image, get(t, image.ID)) {
			t.Fatal("rollback changed original row")
		}
	})

	t.Run("stale pending ordering and limit", func(t *testing.T) {
		cutoff := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
		older := cutoff.Add(-time.Hour)
		oldest := cutoff.Add(-2 * time.Hour)
		fixture := func(status domain.Status, at time.Time) *domain.Image {
			t.Helper()
			image := create(t)
			if status == domain.StatusReady {
				_, err := repo.MarkReady(ctx, image.ID, "image/png", 1)
				must(t, err)
			}
			_, err := pool.Exec(ctx, "UPDATE media.images SET updated_at=$2 WHERE id=$1", image.ID, at)
			must(t, err)
			return image
		}
		checkIDs := func(images []domain.Image, want ...uuid.UUID) {
			t.Helper()
			if len(images) != len(want) {
				t.Fatalf("got %d candidates, want %d", len(images), len(want))
			}
			for i, id := range want {
				if images[i].ID != id {
					t.Fatalf("candidate %d = %v, want %v", i, images[i].ID, id)
				}
			}
		}
		first := fixture(domain.StatusPending, oldest)
		a, b := fixture(domain.StatusPending, older), fixture(domain.StatusPending, older)
		if a.ID.String() > b.ID.String() {
			a, b = b, a
		}
		fixture(domain.StatusPending, cutoff)
		fixture(domain.StatusPending, cutoff.Add(time.Second))
		fixture(domain.StatusReady, oldest)
		pending, err := repo.ListStalePending(ctx, cutoff, 2)
		must(t, err)
		checkIDs(pending, first.ID, a.ID)
		pending, err = repo.ListStalePending(ctx, cutoff, 10)
		must(t, err)
		checkIDs(pending, first.ID, a.ID, b.ID)

	})
	t.Run("object cleanup and purge pagination", func(t *testing.T) {
		first := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		second := first.Add(time.Hour)
		fixture := func(at time.Time, uploaded, confirmed bool) uuid.UUID {
			t.Helper()
			image := create(t)
			if uploaded {
				_, err := repo.MarkReady(ctx, image.ID, "image/png", 1)
				must(t, err)
			}
			_, err := forceDeleted(ctx, image.ID)
			must(t, err)
			var objectDeletedAt *time.Time
			if confirmed {
				objectDeletedAt = &at
			}
			_, err = pool.Exec(ctx, "UPDATE media.images SET deleted_at=$2, object_deleted_at=$3 WHERE id=$1", image.ID, at, objectDeletedAt)
			must(t, err)
			return image.ID
		}
		fixture(first.Add(-time.Hour), false, false)
		objectFirst := fixture(first, true, false)
		objectA, objectB := fixture(second, true, false), fixture(second, true, false)
		if objectA.String() > objectB.String() {
			objectA, objectB = objectB, objectA
		}
		purgeFirst := fixture(first, true, true)
		purgeA, purgeB := fixture(second, true, true), fixture(second, true, true)
		if purgeA.String() > purgeB.String() {
			purgeA, purgeB = purgeB, purgeA
		}
		fixture(second.Add(time.Microsecond), true, true)

		for _, tc := range []struct {
			name       string
			list       func(*repository.CleanupCursor, int) ([]domain.Image, error)
			timestamp  func(domain.Image) *time.Time
			want       []uuid.UUID
			exhaustive bool
		}{
			{"objects", func(after *repository.CleanupCursor, limit int) ([]domain.Image, error) {
				return repo.ListObjectsToDelete(ctx, after, limit)
			}, func(image domain.Image) *time.Time { return image.DeletedAt }, []uuid.UUID{objectFirst, objectA, objectB}, false},
			{"purge", func(after *repository.CleanupCursor, limit int) ([]domain.Image, error) {
				return repo.ListMetadataToPurge(ctx, second, after, limit)
			}, func(image domain.Image) *time.Time { return image.ObjectDeletedAt }, []uuid.UUID{purgeFirst, purgeA, purgeB}, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				page, err := tc.list(nil, 2)
				must(t, err)
				if len(page) != 2 || page[0].ID != tc.want[0] || page[1].ID != tc.want[1] {
					t.Fatalf("first page: %v", page)
				}
				cursor := repository.CleanupCursor{At: *tc.timestamp(page[1]), ID: page[1].ID}
				page, err = tc.list(&cursor, 1)
				must(t, err)
				if len(page) != 1 || page[0].ID != tc.want[2] {
					t.Fatalf("second page: %v", page)
				}
				cursor = repository.CleanupCursor{At: *tc.timestamp(page[0]), ID: page[0].ID}
				page, err = tc.list(&cursor, 100)
				must(t, err)
				if tc.exhaustive && len(page) != 0 {
					t.Fatalf("purge exceeded cutoff: %v", page)
				}
				for _, image := range page {
					if image.Status != domain.StatusDeleted || image.ObjectDeletedAt != nil || !image.UploadCompleted ||
						image.DeletedAt == nil || !image.DeletedAt.After(second) {
						t.Fatalf("unexpected remaining object candidate: %v", image)
					}
				}
				if len(page) > 0 {
					last := page[len(page)-1]
					cursor = repository.CleanupCursor{At: *tc.timestamp(last), ID: last.ID}
					page, err = tc.list(&cursor, 1)
					must(t, err)
					if len(page) != 0 {
						t.Fatalf("unexpected rows at end of traversal: %v", page)
					}
				}
			})
		}
	})

}
