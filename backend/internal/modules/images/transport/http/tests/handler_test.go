package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	httpapi "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
)

type opener func(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error)

func (f opener) OpenPublic(ctx context.Context, id uuid.UUID) (*domain.Image, io.ReadCloser, error) {
	return f(ctx, id)
}

type stream struct {
	io.Reader
	closed bool
	notify chan struct{}
}

func (s *stream) Close() error {
	s.closed = true
	if s.notify != nil {
		close(s.notify)
	}
	return nil
}

func router(images httpapi.UseCase, logs io.Writer) *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Route("/api/v1/images", httpapi.NewHandler(images, slog.New(slog.NewTextHandler(logs, nil))).RegisterRoutes)
	return r
}

func TestImageResponse(t *testing.T) {
	id := uuid.New()
	for _, mime := range []string{"image/jpeg", "image/png"} {
		t.Run(mime, func(t *testing.T) {
			size := int64(4)
			body := &stream{Reader: strings.NewReader("dataEXTRA")}
			r := router(opener(func(_ context.Context, got uuid.UUID) (*domain.Image, io.ReadCloser, error) {
				if got != id {
					t.Fatal("incorrect ID")
				}
				return &domain.Image{ID: id, ObjectKey: "private-object-key", ContentType: &mime, SizeBytes: &size}, body, nil
			}), io.Discard)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/images/"+id.String(), nil)
			req.Header.Set("Content-Type", "text/html")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != 200 || w.Body.String() != "data" || !body.closed {
				t.Fatalf("status=%d body=%q closed=%v", w.Code, w.Body, body.closed)
			}
			for name, want := range map[string]string{"Content-Type": mime, "Content-Length": "4", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"} {
				if w.Header().Get(name) != want {
					t.Fatalf("%s = %q", name, w.Header().Get(name))
				}
			}
			if strings.Contains(fmt.Sprint(w.Header()), "private-object-key") {
				t.Fatal("storage metadata leaked")
			}
		})
	}
}

type imagesRepo struct {
	usecase.ImageRepository
	image *domain.Image
}

func (r imagesRepo) GetByID(context.Context, uuid.UUID) (*domain.Image, error) {
	if r.image == nil {
		return nil, domain.ErrImageNotFound
	}
	return r.image, nil
}

func TestUnavailableImagesLookIdentical(t *testing.T) {
	id := uuid.New().String()
	var want string
	for _, image := range []*domain.Image{
		nil,
		{Status: domain.StatusReady, Visibility: domain.VisibilityPrivate},
		{Status: domain.StatusPending, Visibility: domain.VisibilityPublic},
		{Status: domain.StatusDeleted, Visibility: domain.VisibilityPublic},
	} {
		// A nil storage dependency also verifies that access is denied before opening the object.
		r := router(usecase.New(imagesRepo{image: image}, nil, nil), io.Discard)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/images/"+id+"?allowPrivate=true", nil)
		req.AddCookie(&http.Cookie{Name: "access_token", Value: "irrelevant"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 404 || w.Header().Get("Content-Type") != "application/json" || !strings.Contains(w.Body.String(), `"code":"not_found"`) {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
		}
		if want == "" {
			want = w.Body.String()
		} else if w.Body.String() != want {
			t.Fatal("404 responses differ")
		}
	}
}

func TestImageErrors(t *testing.T) {
	id := uuid.New().String()
	for _, tc := range []struct {
		name, path string
		err        error
		status     int
		code       string
	}{
		{"malformed", "not-a-uuid", nil, 400, "invalid_request"},
		{"zero UUID", uuid.Nil.String(), nil, 400, "invalid_request"},
		{"usecase error", id, errors.New("private S3 endpoint and credential"), 500, "internal_error"},
		{"S3 missing object", id, fmt.Errorf("private object key: %w", storage.ErrObjectNotFound), 500, "internal_error"},
		{"S3 unavailable", id, storage.ErrStorageUnavailable, 503, "service_unavailable"},
		{"PostgreSQL unavailable", id, &net.OpError{Op: "dial", Err: errors.New("private endpoint")}, 503, "service_unavailable"},
		{"timeout", id, context.DeadlineExceeded, 503, "service_unavailable"},
		{"invalid metadata", id, nil, 500, "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &stream{Reader: strings.NewReader("unpublished image")}
			r := router(opener(func(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error) {
				if tc.status == 400 {
					t.Fatal("invalid UUID reached use case")
				}
				return &domain.Image{}, body, tc.err
			}), io.Discard)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/images/"+tc.path, nil))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) ||
				w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "unpublished") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if tc.status != 400 && !body.closed {
				t.Fatal("leaked stream")
			}
		})
	}
}

type readError struct{}

func (readError) Read([]byte) (int, error) { return 0, errors.New("sensitive SDK failure") }

func TestImageAbortsBrokenStream(t *testing.T) {
	id, mime := uuid.New(), "image/png"
	size := int64(10)
	for _, tail := range []io.Reader{strings.NewReader(""), readError{}} {
		t.Run(fmt.Sprintf("%T", tail), func(t *testing.T) {
			var logs bytes.Buffer
			body := &stream{Reader: io.MultiReader(strings.NewReader("data"), tail)}
			r := router(opener(func(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error) {
				return &domain.Image{ContentType: &mime, SizeBytes: &size}, body, nil
			}), &logs)
			w := httptest.NewRecorder()
			aborted := func() (value any) {
				defer func() { value = recover() }()
				r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/images/"+id.String(), nil))
				return nil
			}()
			if aborted != http.ErrAbortHandler || w.Code != 200 || w.Body.String() != "data" || !body.closed ||
				!strings.Contains(logs.String(), "image response interrupted") || strings.Contains(logs.String(), "sensitive") {
				t.Fatalf("abort=%v status=%d body=%q closed=%v logs=%s", aborted, w.Code, w.Body, body.closed, logs.String())
			}
		})
	}
}

type blockingRead struct {
	ctx     context.Context
	started chan struct{}
}

func (r blockingRead) Read([]byte) (int, error) {
	close(r.started)
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestRequestCancellationClosesStream(t *testing.T) {
	started, closed := make(chan struct{}), make(chan struct{})
	mime, size := "image/png", int64(4)
	server := httptest.NewServer(router(opener(func(ctx context.Context, _ uuid.UUID) (*domain.Image, io.ReadCloser, error) {
		return &domain.Image{ContentType: &mime, SizeBytes: &size}, &stream{Reader: blockingRead{ctx, started}, notify: closed}, nil
	}), io.Discard))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/images/"+uuid.NewString(), nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		res, err := server.Client().Do(req)
		if res != nil {
			_ = res.Body.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not start")
	}
	cancel()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("stream was not closed")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("client error: %v", err)
	}
}

func TestHTTPClientSeesUnexpectedEOF(t *testing.T) {
	const available = 64 * 1024
	mime, size := "image/png", int64(available+1)
	server := httptest.NewServer(router(opener(func(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error) {
		return &domain.Image{ContentType: &mime, SizeBytes: &size}, io.NopCloser(strings.NewReader(strings.Repeat("x", available))), nil
	}), io.Discard))
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/images/"+uuid.NewString(), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	n, err := io.Copy(io.Discard, res.Body)
	if res.StatusCode != http.StatusOK || res.ContentLength != size || n == 0 || n >= size || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("status=%d length=%d bytes=%d err=%v", res.StatusCode, res.ContentLength, n, err)
	}
}
