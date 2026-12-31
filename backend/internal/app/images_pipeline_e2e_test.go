package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/nemolucky/SLOY/backend/internal/config"
	catalogdomain "github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	catalogrepo "github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
	catalogusecase "github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/worker"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func imageTestProcessor(t *testing.T, limits config.ImagesConfig) *processing.Processor {
	t.Helper()
	p, err := processing.New(limits)
	mustE2E(t, err)
	return p
}

func imageObjectCount(t *testing.T, e *e2eAPI) int {
	t.Helper()
	n := 0
	for object := range e.objectClient.ListObjects(e.ctx, e.objectBucket, minio.ListObjectsOptions{Recursive: true}) {
		mustE2E(t, object.Err)
		n++
	}
	return n
}

func testImagesPipeline(t *testing.T, e *e2eAPI, accountID uuid.UUID, uploader *http.Client) {
	pixels := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := range 2 {
		for x := range 3 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 120, G: 100, B: 80, A: 255})
		}
	}
	var jpg, opaque, alpha bytes.Buffer
	mustE2E(t, jpeg.Encode(&jpg, pixels, nil))
	mustE2E(t, png.Encode(&opaque, pixels))
	pixels.SetNRGBA(0, 0, color.NRGBA{R: 20, A: 80})
	mustE2E(t, png.Encode(&alpha, pixels))
	webp, err := base64.StdEncoding.DecodeString("UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoDAAIAAUAmJaACdLoAA5gA/vlPP/97Bf+7Bf+7Bf7MfxQCkcB4AA==")
	mustE2E(t, err)
	comment := []byte("private-fixture-metadata")
	tagged := append(bytes.Clone(jpg.Bytes()[:2]), 0xff, 0xfe)
	tagged = binary.BigEndian.AppendUint16(tagged, uint16(len(comment)+2))
	tagged = append(tagged, comment...)
	tagged = append(tagged, jpg.Bytes()[2:]...)
	opaqueData := opaque.Bytes()
	payload := []byte{0, 0, 0, 2, 0, 0, 0, 0}
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
	chunk = append(chunk, "acTL"...)
	chunk = append(chunk, payload...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	animated := append(append(bytes.Clone(opaqueData[:33]), chunk...), opaqueData[33:]...)

	public := e.client(t, false)
	objects, err := storage.NewS3(e.objectClient, e.objectBucket, e.s3Timeout)
	mustE2E(t, err)
	for _, tc := range []struct {
		name  string
		src   []byte
		mime  string
		alpha uint32
	}{
		{"JPEG", tagged, "image/jpeg", 65535}, {"PNG", opaqueData, "image/jpeg", 65535},
		{"transparent PNG", alpha.Bytes(), "image/png", 80 * 257}, {"WebP", webp, "image/jpeg", 65535},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(tc.src))
			mustE2E(t, err)
			persisted, err := e.imageRepo.GetByID(e.ctx, stored.ID)
			mustE2E(t, err)
			meta, err := objects.Stat(e.ctx, stored.ObjectKey)
			mustE2E(t, err)
			if persisted.Status != domain.StatusReady || !persisted.UploadCompleted || persisted.ContentType == nil || persisted.SizeBytes == nil ||
				*persisted.ContentType != tc.mime || meta.ContentType != tc.mime || meta.SizeBytes != *persisted.SizeBytes {
				t.Fatal("DB and S3 disagree")
			}
			s3Stream, _, err := objects.Get(e.ctx, stored.ObjectKey)
			mustE2E(t, err)
			storedBytes, err := io.ReadAll(s3Stream)
			mustE2E(t, err)
			mustE2E(t, s3Stream.Close())
			for _, client := range []*http.Client{public, uploader} {
				req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.server.URL+"/api/v1/images/"+stored.ID.String(), nil)
				mustE2E(t, err)
				res, err := client.Do(req)
				mustE2E(t, err)
				data, err := io.ReadAll(res.Body)
				_ = res.Body.Close()
				mustE2E(t, err)
				if res.StatusCode != 200 || res.ContentLength != meta.SizeBytes || !bytes.Equal(data, storedBytes) ||
					res.Header.Get("Content-Type") != tc.mime || res.Header.Get("Cache-Control") != "no-store" ||
					res.Header.Get("X-Content-Type-Options") != "nosniff" || bytes.Contains(data, comment) ||
					strings.Contains(res.Header.Get("Content-Disposition"), stored.ObjectKey) {
					t.Fatalf("invalid binary HTTP response: %d %v", res.StatusCode, res.Header)
				}
				decoded, _, err := image.Decode(bytes.NewReader(data))
				mustE2E(t, err)
				_, _, _, a := decoded.At(0, 0).RGBA()
				if a != tc.alpha || decoded.Bounds() != pixels.Bounds() {
					t.Fatal("incorrect pixels or alpha")
				}
			}
		})
	}
	t.Run("rejected input leaves no writes", func(t *testing.T) {
		counts := func() (int, int) {
			var rows int
			mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM media.images").Scan(&rows))
			return rows, imageObjectCount(t, e)
		}
		rows, objectsBefore := counts()
		for _, tc := range []struct {
			src  []byte
			want error
		}{
			{make([]byte, 4097), processing.ErrLimitExceeded},
			{animated, processing.ErrUnsupportedFormat},
			{[]byte("GIF89a"), processing.ErrUnsupportedFormat},
			{opaqueData[:len(opaqueData)-5], processing.ErrInvalidImage},
		} {
			_, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(tc.src))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		}
		for _, limit := range []struct {
			out, pixels int64
			width       int
		}{{16, 256, 16}, {4096, 5, 16}, {4096, 256, 2}} {
			p := imageTestProcessor(t, config.ImagesConfig{MaxSizeBytes: 4096, MaxOutputSizeBytes: limit.out, MaxWidth: limit.width, MaxHeight: 16, MaxPixels: limit.pixels, JPEGQuality: 85, MaxConcurrentProcessing: 1})
			svc := usecase.New(e.imageRepo, objects, p, nil)
			if _, err := svc.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData)); !errors.Is(err, processing.ErrLimitExceeded) {
				t.Fatalf("limit: %v", err)
			}
		}
		if after, objectAfter := counts(); rows != after || objectsBefore != objectAfter {
			t.Fatal("rejected input changed PostgreSQL or S3")
		}
	})
	t.Run("private and missing objects", func(t *testing.T) {
		private, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPrivate, bytes.NewReader(opaqueData))
		mustE2E(t, err)
		path := "/images/" + private.ID.String()
		outside := e.request(t, public, http.MethodGet, path, e2eRequest{})
		owner := e.request(t, uploader, http.MethodGet, path, e2eRequest{})
		expectHTTP(t, outside, 404, "not_found")
		expectHTTP(t, owner, 404, "not_found")
		if !bytes.Equal(owner.body, outside.body) {
			t.Fatal("private response changed with identity")
		}
		admin := e.client(t, true)
		email := "images-admin@example.test"
		id, code := e.challenge(t, admin, "/auth/register", email, "")
		account := e.verify(t, admin, id, code).account
		_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET role='admin' WHERE id=$1", account.ID)
		mustE2E(t, err)
		e.clearCooldown(t, email)
		id, code = e.challenge(t, admin, "/auth/login", email, "")
		if got := e.verify(t, admin, id, code).account.Role; got != "admin" {
			t.Fatalf("admin fixture has role %s", got)
		}
		adminResult := e.request(t, admin, http.MethodGet, path, e2eRequest{})
		expectHTTP(t, adminResult, 404, "not_found")
		if !bytes.Equal(adminResult.body, outside.body) {
			t.Fatal("private response changed for admin")
		}

		expectHTTP(t, e.request(t, public, http.MethodGet, "/images/invalid", e2eRequest{}), 400, "invalid_request")
		ready, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData))
		mustE2E(t, err)
		// Use the production router with a delayed reader wrapping a real S3 stream.
		delayed := &cancelableImageObject{ObjectStorage: objects, started: make(chan struct{}), closed: make(chan struct{})}
		delayedServer := httptest.NewTLSServer(e.imageRouter(usecase.New(e.imageRepo, delayed, nil, nil)))
		defer delayedServer.Close()
		requestCtx, cancel := context.WithCancel(e.ctx)
		defer cancel()
		canceledRequest, err := http.NewRequestWithContext(requestCtx, http.MethodGet, delayedServer.URL+"/api/v1/images/"+ready.ID.String(), nil)
		mustE2E(t, err)
		requestDone := make(chan error, 1)
		go func() {
			response, err := delayedServer.Client().Do(canceledRequest)
			if response != nil {
				_ = response.Body.Close()
			}
			requestDone <- err
		}()
		select {
		case <-delayed.started:
		case <-time.After(5 * time.Second):
			t.Fatal("HTTP stream did not start")
		}
		cancel()
		select {
		case <-delayed.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("canceled request left the S3 stream open")
		}
		if err := <-requestDone; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled request: %v", err)
		}

		listener, err := net.Listen("tcp", "127.0.0.1:0")
		mustE2E(t, err)
		endpoint := listener.Addr().String()
		mustE2E(t, listener.Close())
		offline, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4("dummy-test", "dummy-test-secret", ""), MaxRetries: 1})
		mustE2E(t, err)
		disconnected, err := storage.NewS3(offline, e.objectBucket, time.Second)
		mustE2E(t, err)
		server := httptest.NewTLSServer(e.imageRouter(usecase.New(e.imageRepo, disconnected, nil, nil)))
		defer server.Close()
		req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, server.URL+"/api/v1/images/"+ready.ID.String(), nil)
		mustE2E(t, err)
		response, err := server.Client().Do(req)
		mustE2E(t, err)
		errorBody, err := io.ReadAll(response.Body)
		mustE2E(t, err)
		mustE2E(t, response.Body.Close())
		expectHTTP(t, e2eResponse{status: response.StatusCode, body: errorBody}, 503, "service_unavailable")
		if bytes.Contains(errorBody, []byte(endpoint)) {
			t.Fatal("storage endpoint leaked")
		}
		if _, err := usecase.New(e.imageRepo, disconnected, imageTestProcessor(t, config.ImagesConfig{
			MaxSizeBytes: 4096, MaxOutputSizeBytes: 4096, MaxWidth: 16, MaxHeight: 16, MaxPixels: 256, JPEGQuality: 85, MaxConcurrentProcessing: 1,
		}), nil).Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData)); !errors.Is(err, storage.ErrStorageUnavailable) {
			t.Fatalf("upload against offline S3: %v", err)
		}

		mustE2E(t, objects.Delete(e.ctx, ready.ObjectKey))
		expectHTTP(t, e.request(t, public, http.MethodGet, "/images/"+ready.ID.String(), e2eRequest{}), 500, "internal_error")
	})
	t.Run("link transaction overlaps logical deletion", func(t *testing.T) {
		ready, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData))
		mustE2E(t, err)
		deletion := make(chan error, 1)
		err = postgres.NewTxManager(e.pool).WithTx(e.ctx, func(tx context.Context) error {
			db, err := postgres.Executor(tx, e.pool)
			if err != nil {
				return err
			}
			var status domain.Status
			if err := db.QueryRow(tx, "SELECT status FROM media.images WHERE id=$1 FOR UPDATE", ready.ID).Scan(&status); err != nil {
				return err
			}
			if status != domain.StatusReady {
				return domain.ErrInvalidImageTransition
			}
			_, err = db.Exec(tx, `WITH product AS (
    INSERT INTO catalog.products(title,price,unit) VALUES ('Concurrent image link',1,'piece') RETURNING id
   ) INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$1 FROM product`, ready.ID)
			if err != nil {
				return err
			}
			started := make(chan struct{})
			go func() {
				close(started)
				_, err := e.images.Delete(e.ctx, ready.ID)
				deletion <- err
			}()
			<-started
			return nil
		})
		mustE2E(t, err)
		if err := <-deletion; !errors.Is(err, domain.ErrInvalidImageTransition) {
			t.Fatalf("ready deletion raced past the link contract: %v", err)
		}
		_, err = objects.Stat(e.ctx, ready.ObjectKey)
		mustE2E(t, err)
	})

	t.Run("Catalog upload publication detach and cleanup", func(t *testing.T) {
		ctx := e.ctx
		tx := postgres.NewRootTxManager(e.pool)
		catalog := catalogusecase.New(catalogrepo.NewPostgres(e.pool), tx, e.images)
		stored, err := e.images.Upload(ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData))
		mustE2E(t, err)
		input := catalogusecase.CreateProductInput{Title: "S3 lifecycle", Price: 50, Unit: catalogdomain.UnitPiece, ImageIDs: []uuid.UUID{stored.ID, uuid.New()}}
		if _, err := catalog.CreateProduct(ctx, input); !errors.Is(err, domain.ErrImageNotFound) {
			t.Fatalf("create with missing attachment: %v", err)
		}
		_, err = objects.Stat(ctx, stored.ObjectKey)
		mustE2E(t, err)
		category, err := catalog.CreateCategory(ctx, catalogusecase.CreateCategoryInput{Title: "S3 lifecycle"})
		mustE2E(t, err)
		input.ImageIDs = input.ImageIDs[:1]
		input.CategoryIDs = []uuid.UUID{category.ID}
		product, err := catalog.CreateProduct(ctx, input)
		mustE2E(t, err)
		active, empty := true, []uuid.UUID{}
		_, err = catalog.UpdateProduct(ctx, product.ID, catalogusecase.UpdateProductInput{
			IsActive: catalogusecase.Field[bool]{Present: true, Value: &active},
		})
		mustE2E(t, err)
		path := "/images/" + stored.ID.String()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.server.URL+"/api/v1"+path, nil)
		mustE2E(t, err)
		response, err := public.Do(req)
		mustE2E(t, err)
		data, err := io.ReadAll(response.Body)
		mustE2E(t, err)
		mustE2E(t, response.Body.Close())
		if response.StatusCode != http.StatusOK || int64(len(data)) != *stored.SizeBytes {
			t.Fatalf("ready image GET: status=%d bytes=%d", response.StatusCode, len(data))
		}
		if err := catalog.DeleteAdminImage(ctx, stored.ID); !errors.Is(err, domain.ErrImageReferenced) {
			t.Fatalf("delete linked image: %v", err)
		}
		missing := []uuid.UUID{uuid.New()}
		if _, err := catalog.UpdateProduct(ctx, product.ID, catalogusecase.UpdateProductInput{
			ImageIDs: catalogusecase.Field[[]uuid.UUID]{Present: true, Value: &missing},
		}); !errors.Is(err, domain.ErrImageNotFound) {
			t.Fatalf("replace with missing image: %v", err)
		}
		if err := catalog.DeleteAdminImage(ctx, stored.ID); !errors.Is(err, domain.ErrImageReferenced) {
			t.Fatalf("failed replacement lost original link: %v", err)
		}
		active = false
		_, err = catalog.UpdateProduct(ctx, product.ID, catalogusecase.UpdateProductInput{
			IsActive:    catalogusecase.Field[bool]{Present: true, Value: &active},
			CategoryIDs: catalogusecase.Field[[]uuid.UUID]{Present: true, Value: &empty},
			ImageIDs:    catalogusecase.Field[[]uuid.UUID]{Present: true, Value: &empty},
		})
		mustE2E(t, err)
		mustE2E(t, catalog.DeleteAdminImage(ctx, stored.ID))
		expectHTTP(t, e.request(t, public, http.MethodGet, path, e2eRequest{}), 404, "not_found")

		failure := errors.New("injected S3 delete failure")
		storageFailure := &uploadFaultStorage{ObjectStorage: objects, failDelete: true, failure: failure}
		failing := usecase.New(e.imageRepo, storageFailure, nil, tx)
		if changed, err := failing.CleanupObject(ctx, stored.ID); changed || !errors.Is(err, failure) {
			t.Fatalf("failed cleanup: changed=%t err=%v", changed, err)
		}
		metadata, err := e.imageRepo.GetByID(ctx, stored.ID)
		mustE2E(t, err)
		if metadata.Status != domain.StatusDeleted || metadata.ObjectDeletedAt != nil || !metadata.UploadCompleted {
			t.Fatal("failed cleanup lost its retryable state")
		}
		settings := config.ImagesCleanupConfig{Interval: 10 * time.Millisecond, PendingTTL: time.Hour, DeletedRetention: time.Hour, BatchSize: 20}
		job := worker.NewCleanup(e.imageRepo, e.images, slog.New(slog.NewTextHandler(io.Discard, nil)), settings, time.Second)
		workerCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		done := make(chan struct{})
		go func() { defer close(done); job.Run(workerCtx) }()
		defer func() { stop(); <-done }()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for metadata.ObjectDeletedAt == nil {
			select {
			case <-workerCtx.Done():
				t.Fatal("worker did not confirm object deletion")
			case <-tick.C:
			}
			metadata, err = e.imageRepo.GetByID(ctx, stored.ID)
			mustE2E(t, err)
		}
		if _, err := objects.Stat(ctx, stored.ObjectKey); !errors.Is(err, storage.ErrObjectNotFound) {
			t.Fatalf("S3 object still accessible: %v", err)
		}
		if changed, err := e.images.CleanupObject(ctx, stored.ID); changed || err != nil {
			t.Fatalf("repeated cleanup: changed=%t err=%v", changed, err)
		}
	})

	t.Run("parallel uploads and GET", func(t *testing.T) {
		results := make(chan error, 4)
		for range 4 {
			go func() {
				stored, err := e.images.Upload(e.ctx, accountID, domain.VisibilityPublic, bytes.NewReader(opaqueData))
				if err != nil {
					results <- err
					return
				}
				req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.server.URL+"/api/v1/images/"+stored.ID.String(), nil)
				if err != nil {
					results <- err
					return
				}
				for range 3 {
					res, err := public.Do(req)
					if err != nil {
						results <- err
						return
					}
					n, err := io.Copy(io.Discard, res.Body)
					_ = res.Body.Close()
					if err != nil || res.StatusCode != 200 || stored.SizeBytes == nil || n != *stored.SizeBytes {
						results <- errors.New("parallel stream incomplete")
						return
					}
				}
				results <- nil
			}()
		}
		for range 4 {
			mustE2E(t, <-results)
		}
	})
	testImagesFaults(t, e, accountID, opaqueData, objects)
}

type uploadFaultRepo struct {
	usecase.ImageRepository
	id                               uuid.UUID
	key                              string
	failCreate, failReady, lostReady bool
	failure                          error
}

func (r *uploadFaultRepo) CreatePending(ctx context.Context, id, account uuid.UUID, key string, v domain.Visibility) (*domain.Image, error) {
	r.id, r.key = id, key
	if r.failCreate {
		return nil, r.failure
	}
	return r.ImageRepository.CreatePending(ctx, id, account, key, v)
}
func (r *uploadFaultRepo) MarkReady(ctx context.Context, id uuid.UUID, mime string, size int64) (*domain.Image, error) {
	if r.failReady {
		return nil, r.failure
	}
	result, err := r.ImageRepository.MarkReady(ctx, id, mime, size)
	if err == nil && r.lostReady {
		return nil, r.failure
	}
	return result, err
}

type uploadFaultStorage struct {
	usecase.ObjectStorage
	skipPut, lostPut, failDelete bool
	puts                         int
	cancel                       context.CancelFunc
	failure                      error
}

func (s *uploadFaultStorage) Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error {
	s.puts++
	if s.skipPut {
		return s.failure
	}
	if err := s.ObjectStorage.Put(ctx, key, r, size, mime); err != nil {
		return err
	}
	if s.cancel != nil {
		s.cancel()
		return context.Canceled
	}
	if s.lostPut {
		return s.failure
	}
	return nil
}
func (s *uploadFaultStorage) Delete(ctx context.Context, key string) error {
	if s.failDelete {
		return s.failure
	}
	return s.ObjectStorage.Delete(ctx, key)
}

func testImagesFaults(t *testing.T, e *e2eAPI, owner uuid.UUID, src []byte, objects *storage.S3) {
	failure := errors.New("injected failure")
	p := imageTestProcessor(t, config.ImagesConfig{MaxSizeBytes: 4096, MaxOutputSizeBytes: 4096, MaxWidth: 16, MaxHeight: 16, MaxPixels: 256, JPEGQuality: 85, MaxConcurrentProcessing: 1})
	for _, tc := range []struct {
		name    string
		setup   func(*uploadFaultRepo, *uploadFaultStorage, context.CancelFunc)
		status  domain.Status
		present bool
	}{
		{"CreatePending", func(r *uploadFaultRepo, _ *uploadFaultStorage, _ context.CancelFunc) { r.failCreate = true }, "", false},
		{"Put fails", func(_ *uploadFaultRepo, s *uploadFaultStorage, _ context.CancelFunc) { s.skipPut = true }, domain.StatusDeleted, false},
		{"lost Put reply", func(_ *uploadFaultRepo, s *uploadFaultStorage, _ context.CancelFunc) { s.lostPut = true }, domain.StatusDeleted, false},
		{"MarkReady fails", func(r *uploadFaultRepo, _ *uploadFaultStorage, _ context.CancelFunc) { r.failReady = true }, domain.StatusDeleted, false},
		{"lost MarkReady reply", func(r *uploadFaultRepo, _ *uploadFaultStorage, _ context.CancelFunc) { r.lostReady = true }, domain.StatusReady, true},
		{"compensation fails", func(_ *uploadFaultRepo, s *uploadFaultStorage, _ context.CancelFunc) {
			s.lostPut = true
			s.failDelete = true
		}, domain.StatusDeleted, true},
		{"request cancellation", func(_ *uploadFaultRepo, s *uploadFaultStorage, c context.CancelFunc) { s.cancel = c }, domain.StatusDeleted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(e.ctx)
			defer cancel()
			repo := &uploadFaultRepo{ImageRepository: e.imageRepo, failure: failure}
			obj := &uploadFaultStorage{ObjectStorage: objects, failure: failure}
			tc.setup(repo, obj, cancel)
			_, err := usecase.New(repo, obj, p, nil).Upload(ctx, owner, domain.VisibilityPublic, bytes.NewReader(src))
			if !errors.Is(err, failure) && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected fault result: %v", err)
			}
			image, err := e.imageRepo.GetByID(e.ctx, repo.id)
			if tc.status == "" {
				if !errors.Is(err, domain.ErrImageNotFound) || obj.puts != 0 {
					t.Fatal("failed insert reached storage")
				}
			} else {
				mustE2E(t, err)
				if image.Status != tc.status || image.ObjectDeletedAt != nil {
					t.Fatalf("unexpected failed upload state: %+v", image)
				}
			}
			_, err = objects.Stat(e.ctx, repo.key)
			if tc.present {
				mustE2E(t, err)
			} else if !errors.Is(err, storage.ErrObjectNotFound) {
				t.Fatalf("stat: %v", err)
			}
		})
	}
}

type cancelableImageObject struct {
	usecase.ObjectStorage
	started, closed chan struct{}
}

func (s *cancelableImageObject) Get(ctx context.Context, key string) (io.ReadCloser, storage.Metadata, error) {
	stream, meta, err := s.ObjectStorage.Get(ctx, key)
	if err != nil {
		return nil, meta, err
	}
	return &cancelableImageStream{ReadCloser: stream, ctx: ctx, started: s.started, closed: s.closed}, meta, nil
}

type cancelableImageStream struct {
	io.ReadCloser
	ctx             context.Context
	started, closed chan struct{}
}

func (s *cancelableImageStream) Read([]byte) (int, error) {
	close(s.started)
	<-s.ctx.Done()
	return 0, s.ctx.Err()
}

func (s *cancelableImageStream) Close() error {
	err := s.ReadCloser.Close()
	close(s.closed)
	return err
}
