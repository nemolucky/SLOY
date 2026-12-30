package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/worker"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func testImagesUseCase(t *testing.T, e *e2eAPI) {
	client := e.client(t, true)
	id, code := e.challenge(t, client, "/auth/register", "images-usecase@example.test", "")
	account := e.verify(t, client, id, code).account
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 1))
	pixels.Set(0, 0, color.White)
	pixels.Set(1, 0, color.White)
	var input bytes.Buffer
	mustE2E(t, png.Encode(&input, pixels))
	err := postgres.NewTxManager(e.pool).WithTx(e.ctx, func(ctx context.Context) error {
		_, err := e.images.Upload(ctx, account.ID, domain.VisibilityPublic, bytes.NewReader(input.Bytes()))
		return err
	})
	if !errors.Is(err, postgres.ErrNestedTransaction) {
		t.Fatalf("upload inside transaction: %v", err)
	}

	created, err := e.images.Upload(e.ctx, account.ID, domain.VisibilityPublic, &input)
	mustE2E(t, err)
	if created.Status != domain.StatusReady || created.UploadedBy != account.ID || created.ContentType == nil || *created.ContentType != "image/jpeg" {
		t.Fatalf("unexpected upload: %+v", created)
	}
	opened, err := e.images.OpenPublic(e.ctx, created.ID)
	mustE2E(t, err)
	defer func() { _ = opened.Body.Close() }()
	decoded, err := jpeg.Decode(opened.Body)
	mustE2E(t, err)
	if created.SizeBytes == nil || opened.SizeBytes != *created.SizeBytes || opened.ContentType != *created.ContentType || decoded.Bounds() != pixels.Bounds() {
		t.Fatal("stored image differs from upload")
	}
	// Exercise the public route over TLS without a CookieJar or CSRF header.
	public := e.client(t, false)
	req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.server.URL+"/api/v1/images/"+created.ID.String(), nil)
	mustE2E(t, err)
	response, err := public.Do(req)
	mustE2E(t, err)
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/jpeg" ||
		response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("X-Content-Type-Options") != "nosniff" ||
		created.SizeBytes == nil || response.ContentLength != *created.SizeBytes {
		t.Fatalf("unexpected public response: %d %v", response.StatusCode, response.Header)
	}
	if strings.Contains(fmt.Sprint(response.Header), created.ObjectKey) {
		t.Fatal("storage metadata leaked")
	}
	served, err := jpeg.Decode(response.Body)
	mustE2E(t, err)
	if served.Bounds() != pixels.Bounds() {
		t.Fatal("served image dimensions differ")
	}
	mustE2E(t, response.Body.Close())
	expectHTTP(t, e.request(t, public, http.MethodGet, "/images/"+uuid.NewString(), e2eRequest{}), 404, "not_found")

	if _, err := e.images.Delete(e.ctx, created.ID); !errors.Is(err, domain.ErrInvalidImageTransition) {
		t.Fatalf("ready image deletion: %v", err)
	}
	mustE2E(t, opened.Body.Close())
	testImageCleanup(t, e, account.ID, created)
	t.Run("pipeline", func(t *testing.T) { testImagesPipeline(t, e, account.ID, client) })
}

func testImageCleanup(t *testing.T, e *e2eAPI, uploader uuid.UUID, ready *domain.Image) {
	ctx := e.ctx
	// A pending upload may still complete after its row is logically deleted.
	abandonedID := uuid.New()
	pending, err := e.imageRepo.CreatePending(ctx, abandonedID, uploader, "images/"+abandonedID.String(), domain.VisibilityPublic)
	mustE2E(t, err)
	_, err = e.pool.Exec(ctx, "UPDATE media.images SET updated_at=now()-interval '2 hours' WHERE id=$1", pending.ID)
	mustE2E(t, err)
	freshID := uuid.New()
	fresh, err := e.imageRepo.CreatePending(ctx, freshID, uploader, "images/"+freshID.String(), domain.VisibilityPrivate)
	mustE2E(t, err)
	stale, err := e.imageRepo.ListStalePending(ctx, time.Now().Add(-time.Hour), 10)
	mustE2E(t, err)
	if len(stale) != 1 || stale[0].ID != pending.ID {
		t.Fatal("unexpected pending TTL selection")
	}
	for _, id := range []uuid.UUID{pending.ID, fresh.ID} {
		changed, err := e.images.CleanupObject(ctx, id)
		mustE2E(t, err)
		current, err := e.imageRepo.GetByID(ctx, id)
		mustE2E(t, err)
		if changed || current.Status != domain.StatusPending {
			t.Fatal("worker path modified an unconfirmed upload")
		}
	}
	anon := e.client(t, false)
	expectHTTP(t, e.request(t, anon, http.MethodGet, "/images/"+pending.ID.String(), e2eRequest{}), 404, "not_found")
	_, err = e.images.Delete(ctx, pending.ID)
	mustE2E(t, err)
	expectHTTP(t, e.request(t, anon, http.MethodGet, "/images/"+pending.ID.String(), e2eRequest{}), 404, "not_found")
	changed, err := e.images.CleanupObject(ctx, pending.ID)
	mustE2E(t, err)
	if changed {
		t.Fatal("unconfirmed Put was marked cleaned")
	}
	_, err = e.objectClient.PutObject(ctx, e.objectBucket, pending.ObjectKey, strings.NewReader("late"), 4, minio.PutObjectOptions{})
	mustE2E(t, err)
	changed, err = e.images.CleanupObject(ctx, pending.ID)
	mustE2E(t, err)
	if changed {
		t.Fatal("late Put was marked cleaned")
	}
	left, err := e.imageRepo.GetByID(ctx, pending.ID)
	mustE2E(t, err)
	if left.ObjectDeletedAt != nil {
		t.Fatal("late Put lost its cleanup metadata")
	}
	_, err = e.objectClient.StatObject(ctx, e.objectBucket, pending.ObjectKey, minio.StatObjectOptions{})
	mustE2E(t, err)

	// Simulate the future trusted deletion path for an unreferenced ready image.
	_, err = e.imageRepo.MarkDeleted(ctx, ready.ID)
	mustE2E(t, err)
	// A new linker takes the row lock and rejects deleted even if the FK would accept it.
	linkRejected := make(chan bool, 1)
	go func() {
		err := postgres.NewTxManager(e.pool).WithTx(ctx, func(ctx context.Context) error {
			db, err := postgres.Executor(ctx, e.pool)
			if err != nil {
				return err
			}
			var status domain.Status
			if err := db.QueryRow(ctx, "SELECT status FROM media.images WHERE id=$1 FOR UPDATE", ready.ID).Scan(&status); err != nil {
				return err
			}
			if status != domain.StatusReady {
				return domain.ErrInvalidImageTransition
			}
			return nil
		})
		linkRejected <- errors.Is(err, domain.ErrInvalidImageTransition)
	}()

	// Simulate a crash after S3 Delete and before recording its success.
	mustE2E(t, e.objectClient.RemoveObject(ctx, e.objectBucket, ready.ObjectKey, minio.RemoveObjectOptions{}))
	var liveInput bytes.Buffer
	mustE2E(t, png.Encode(&liveInput, image.NewGray(image.Rect(0, 0, 1, 1))))
	live, err := e.images.Upload(ctx, uploader, domain.VisibilityPublic, &liveInput)
	mustE2E(t, err)
	_, err = e.imageRepo.MarkDeleted(ctx, live.ID)
	mustE2E(t, err)
	_, err = e.objectClient.StatObject(ctx, e.objectBucket, live.ObjectKey, minio.StatObjectOptions{})
	mustE2E(t, err)

	settings := config.ImagesCleanupConfig{Interval: 10 * time.Millisecond, PendingTTL: time.Hour, DeletedRetention: time.Hour, BatchSize: 2}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	workersCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	done := make(chan struct{}, 2)
	for range 2 {
		job := worker.NewCleanup(e.imageRepo, e.images, log, settings, time.Second)
		go func() { defer func() { done <- struct{}{} }(); job.Run(workersCtx) }()
	}
	defer func() { stop(); <-done; <-done }()
	var deleted *domain.Image
	for {
		deleted, err = e.imageRepo.GetByID(workersCtx, ready.ID)
		mustE2E(t, err)
		confirmedLive, err := e.imageRepo.GetByID(workersCtx, live.ID)
		mustE2E(t, err)
		if deleted.ObjectDeletedAt != nil && confirmedLive.ObjectDeletedAt != nil {
			break
		}
		select {
		case <-workersCtx.Done():
			t.Fatal("cleanup workers did not confirm deletion")
		case <-time.After(10 * time.Millisecond):
		}
	}
	_, err = e.objectClient.StatObject(ctx, e.objectBucket, live.ObjectKey, minio.StatObjectOptions{})
	if minio.ToErrorResponse(err).Code != "NoSuchKey" {
		t.Fatalf("cleanup left object: %v", err)
	}

	if !<-linkRejected {
		t.Fatal("link contract allowed a deleted image")
	}

	if deleted.ObjectDeletedAt == nil || deleted.DeletedAt == nil || deleted.ObjectDeletedAt.Before(*deleted.DeletedAt) {
		t.Fatal("invalid cleanup timestamps")
	}
	changed, err = e.images.CleanupObject(ctx, ready.ID)
	mustE2E(t, err)
	if changed {
		t.Fatal("confirmed object was processed again")
	}
	before := deleted.ObjectDeletedAt.Add(-time.Microsecond)
	changed, err = e.imageRepo.PurgeMetadata(ctx, ready.ID, before)
	mustE2E(t, err)
	if changed {
		t.Fatal("metadata removed before inclusive cutoff")
	}
	changed, err = e.imageRepo.PurgeMetadata(ctx, ready.ID, *deleted.ObjectDeletedAt)
	mustE2E(t, err)
	if !changed {
		t.Fatal("metadata purge did not include boundary")
	}
	if _, err := e.imageRepo.GetByID(ctx, ready.ID); !errors.Is(err, domain.ErrImageNotFound) {
		t.Fatalf("purge: %v", err)
	}
}
