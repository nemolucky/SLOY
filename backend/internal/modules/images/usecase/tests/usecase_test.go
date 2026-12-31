package usecase_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/processing"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
)

type fixture struct {
	usecase.ImageRepository
	t                                                                              *testing.T
	calls                                                                          []string
	image                                                                          domain.Image
	processErr, createErr, putErr, readyErr, getErr, deleteErr, removeErr, openErr error
	committedReady, readyDuringCleanup, objectExists                               bool
	cancel                                                                         context.CancelFunc
	stream                                                                         *trackedStream
	metadata                                                                       storage.Metadata
}

type trackedStream struct {
	io.Reader
	closed bool
}

func (s *trackedStream) Close() error { s.closed = true; return nil }

func (f *fixture) ProcessAndUse(_ context.Context, _ io.Reader, use func(processing.Result) error) error {
	f.calls = append(f.calls, "process")
	if f.processErr != nil {
		return f.processErr
	}
	return use(processing.Result{Data: []byte("encoded"), ContentType: "image/png", SizeBytes: 7, Width: 1, Height: 1})
}

func (f *fixture) CreatePending(_ context.Context, id, accountID uuid.UUID, key string, visibility domain.Visibility) (*domain.Image, error) {
	f.calls = append(f.calls, "pending")
	if id.Version() != 7 || key != "images/"+id.String() || accountID == uuid.Nil || !visibility.IsValid() {
		f.t.Fatal("invalid pending parameters")
	}
	f.image = domain.Image{ID: id, UploadedBy: accountID, ObjectKey: key, Visibility: visibility, Status: domain.StatusPending}
	return &f.image, f.createErr
}

func (f *fixture) GetByID(_ context.Context, id uuid.UUID) (*domain.Image, error) {
	f.calls = append(f.calls, "lookup")
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.image.ID != id {
		return nil, domain.ErrImageNotFound
	}
	image := f.image
	return &image, nil
}

func (f *fixture) MarkReady(_ context.Context, id uuid.UUID, mime string, size int64) (*domain.Image, error) {
	f.calls = append(f.calls, "ready")
	if id != f.image.ID || mime != "image/png" || size != 7 {
		f.t.Fatal("incorrect processed metadata")
	}
	if f.readyErr == nil || f.committedReady {
		f.image.Status = domain.StatusReady
		f.image.ContentType = &mime
		f.image.SizeBytes = &size
	}
	return &f.image, f.readyErr
}

func (f *fixture) MarkPendingDeleted(ctx context.Context, id uuid.UUID) (*domain.Image, bool, error) {
	f.calls = append(f.calls, "delete pending")
	if f.cancel != nil {
		if _, ok := ctx.Deadline(); ctx.Err() != nil || !ok {
			f.t.Fatal("cleanup context must be live and bounded")
		}
	}
	if f.deleteErr != nil {
		return nil, false, f.deleteErr
	}
	if id != f.image.ID {
		return nil, false, domain.ErrImageNotFound
	}
	if f.readyDuringCleanup {
		f.image.Status = domain.StatusReady
	}
	switch f.image.Status {
	case domain.StatusPending:
		f.image.Status = domain.StatusDeleted
		return &f.image, true, nil
	case domain.StatusDeleted:
		return &f.image, false, nil
	default:
		return nil, false, domain.ErrInvalidImageTransition
	}
}

func (f *fixture) Put(_ context.Context, key string, reader io.Reader, size int64, mime string) error {
	f.calls = append(f.calls, "put")
	var got bytes.Buffer
	_, err := io.Copy(&got, reader)
	if err != nil || got.String() != "encoded" || key != f.image.ObjectKey || mime != "image/png" || size != 7 {
		f.t.Fatal("bad Put arguments")
	}
	f.objectExists = true
	if f.cancel != nil {
		f.cancel()
	}
	return f.putErr
}

func (f *fixture) Get(_ context.Context, key string) (io.ReadCloser, storage.Metadata, error) {
	f.calls = append(f.calls, "open")
	if key != f.image.ObjectKey {
		f.t.Fatal("wrong object key")
	}
	if f.stream == nil {
		return nil, f.metadata, f.openErr
	}
	return f.stream, f.metadata, f.openErr
}

func (f *fixture) Delete(ctx context.Context, key string) error {
	f.calls = append(f.calls, "remove object")
	if key != f.image.ObjectKey || f.image.Status != domain.StatusDeleted || ctx.Err() != nil {
		f.t.Fatal("unsafe object deletion")
	}
	if f.removeErr == nil {
		f.objectExists = false
	}
	return f.removeErr
}

func (f *fixture) checkCalls(want []string) {
	f.t.Helper()
	if !reflect.DeepEqual(want, f.calls) {
		f.t.Fatalf("calls = %v, want %v", f.calls, want)
	}
}

func TestUpload(t *testing.T) {
	failure := errors.New("operation failed")
	cleanupFailure := errors.New("cleanup failed")
	for _, tc := range []struct {
		name          string
		configure     func(*fixture)
		want, cleanup error
		calls         []string
		status        domain.Status
		object        bool
	}{
		{"success", func(*fixture) {}, nil, nil, []string{"process", "pending", "put", "ready"}, domain.StatusReady, true},
		{"processor", func(f *fixture) { f.processErr = failure }, failure, nil, []string{"process"}, "", false},
		{"pending response lost", func(f *fixture) { f.createErr = failure }, failure, nil, []string{"process", "pending"}, domain.StatusPending, false},
		{"put response lost", func(f *fixture) { f.putErr = failure }, failure, nil, []string{"process", "pending", "put", "delete pending", "remove object"}, domain.StatusDeleted, false},
		{"ready fails before commit", func(f *fixture) { f.readyErr = failure }, failure, nil, []string{"process", "pending", "put", "ready", "lookup", "delete pending", "remove object"}, domain.StatusDeleted, false},
		{"ready response lost", func(f *fixture) { f.readyErr = failure; f.committedReady = true }, failure, nil, []string{"process", "pending", "put", "ready", "lookup"}, domain.StatusReady, true},
		{"state unknown", func(f *fixture) { f.readyErr = failure; f.getErr = cleanupFailure }, failure, cleanupFailure, []string{"process", "pending", "put", "ready", "lookup"}, domain.StatusPending, true},
		{"ready wins cleanup race", func(f *fixture) { f.readyErr = failure; f.readyDuringCleanup = true }, failure, domain.ErrInvalidImageTransition, []string{"process", "pending", "put", "ready", "lookup", "delete pending"}, domain.StatusReady, true},
		{"transition unconfirmed", func(f *fixture) { f.putErr = failure; f.deleteErr = cleanupFailure }, failure, cleanupFailure, []string{"process", "pending", "put", "delete pending"}, domain.StatusPending, true},
		{"object cleanup fails", func(f *fixture) { f.putErr = failure; f.removeErr = cleanupFailure }, failure, cleanupFailure, []string{"process", "pending", "put", "delete pending", "remove object"}, domain.StatusDeleted, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fixture{t: t}
			tc.configure(f)
			account := uuid.New()
			image, err := usecase.New(f, f, f, nil).Upload(t.Context(), account, domain.VisibilityPrivate, strings.NewReader("untrusted"))
			if !errors.Is(err, tc.want) || (tc.cleanup != nil && !errors.Is(err, tc.cleanup)) || (image != nil) != (tc.want == nil) {
				t.Fatalf("upload returned %v, %v", image, err)
			}
			if image != nil && (image.UploadedBy != account || image.Visibility != domain.VisibilityPrivate) {
				t.Fatal("incorrect uploader or visibility")
			}
			if f.image.Status != tc.status || f.objectExists != tc.object {
				t.Fatalf("unexpected persisted state: %v, object %v", f.image.Status, f.objectExists)
			}
			f.checkCalls(tc.calls)
		})
	}
}

func TestUploadValidationAndCancellation(t *testing.T) {
	account := uuid.New()
	for _, tc := range []struct {
		id         uuid.UUID
		visibility domain.Visibility
		reader     io.Reader
	}{
		{uuid.Nil, domain.VisibilityPublic, strings.NewReader("x")},
		{account, "unknown", strings.NewReader("x")},
		{account, domain.VisibilityPublic, nil},
	} {
		f := &fixture{t: t}
		_, err := usecase.New(f, f, f, nil).Upload(t.Context(), tc.id, tc.visibility, tc.reader)
		if !errors.Is(err, domain.ErrInvalidImage) {
			t.Fatal(err)
		}
		f.checkCalls(nil)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := &fixture{t: t, cancel: cancel, putErr: context.Canceled}
	_, err := usecase.New(f, f, f, nil).Upload(ctx, account, domain.VisibilityPublic, strings.NewReader("x"))
	if !errors.Is(err, context.Canceled) || f.objectExists {
		t.Fatalf("canceled upload: %v", err)
	}
	f.checkCalls([]string{"process", "pending", "put", "delete pending", "remove object"})
	f.calls = nil
	_, err = usecase.New(f, f, f, nil).Upload(ctx, account, domain.VisibilityPublic, strings.NewReader("x"))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.checkCalls(nil)
}

func TestPublicRead(t *testing.T) {
	mime, size := "image/png", int64(7)
	for _, tc := range []struct {
		name          string
		status        domain.Status
		visibility    domain.Visibility
		metadata      storage.Metadata
		openErr, want error
		open, close   bool
	}{
		{"public", domain.StatusReady, domain.VisibilityPublic, storage.Metadata{SizeBytes: 7, ContentType: mime}, nil, nil, true, false},
		{"private", domain.StatusReady, domain.VisibilityPrivate, storage.Metadata{}, nil, domain.ErrImageNotFound, false, false},
		{"pending", domain.StatusPending, domain.VisibilityPublic, storage.Metadata{}, nil, domain.ErrImageNotFound, false, false},
		{"deleted", domain.StatusDeleted, domain.VisibilityPublic, storage.Metadata{}, nil, domain.ErrImageNotFound, false, false},
		{"missing object", domain.StatusReady, domain.VisibilityPublic, storage.Metadata{}, storage.ErrObjectNotFound, storage.ErrObjectNotFound, true, false},
		{"wrong size", domain.StatusReady, domain.VisibilityPublic, storage.Metadata{SizeBytes: 8, ContentType: mime}, nil, usecase.ErrObjectMetadataMismatch, true, true},
		{"wrong MIME", domain.StatusReady, domain.VisibilityPublic, storage.Metadata{SizeBytes: 7, ContentType: "image/jpeg"}, nil, usecase.ErrObjectMetadataMismatch, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fixture{t: t, metadata: tc.metadata, openErr: tc.openErr, image: domain.Image{
				ID: uuid.New(), UploadedBy: uuid.New(), ObjectKey: "images/example", Status: tc.status, Visibility: tc.visibility, ContentType: &mime, SizeBytes: &size, UploadCompleted: tc.status == domain.StatusReady,
			}}
			if tc.openErr == nil {
				f.stream = &trackedStream{Reader: strings.NewReader("encoded")}
			}
			image, err := usecase.New(f, f, f, nil).OpenPublic(t.Context(), f.image.ID)
			if !errors.Is(err, tc.want) || (image.Body != nil) != (err == nil) || (err != nil && image != (usecase.PublicImage{})) {
				t.Fatalf("unexpected read result: %v, %v", image, err)
			}
			wantCalls := []string{"lookup"}
			if tc.open {
				wantCalls = append(wantCalls, "open")
			}
			f.checkCalls(wantCalls)
			if f.stream != nil && f.stream.closed != tc.close {
				t.Fatal("unexpected stream close state")
			}
			if image.Body != nil {
				_ = image.Body.Close()
				if image.ContentType != mime || image.SizeBytes != size || !f.stream.closed {
					t.Fatal("invalid metadata or ownership of opened image")
				}
			}
		})
	}
}

func TestDeleteOnlyPendingOrDeleted(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusPending, domain.StatusReady, domain.StatusDeleted} {
		t.Run(string(status), func(t *testing.T) {
			f := &fixture{t: t, image: domain.Image{ID: uuid.New(), Status: status}, objectExists: true}
			service := usecase.New(f, f, f, nil)
			result, err := service.Delete(t.Context(), f.image.ID)
			if status == domain.StatusReady {
				if !errors.Is(err, domain.ErrInvalidImageTransition) || f.image.Status != status {
					t.Fatal("ready deletion was not blocked")
				}
				f.checkCalls([]string{"delete pending"})
				return
			}
			if err != nil || result.Status != domain.StatusDeleted {
				t.Fatalf("delete: %v, %v", result, err)
			}
			if _, err = service.Delete(t.Context(), f.image.ID); err != nil || !f.objectExists {
				t.Fatal("logical delete must be idempotent and retain the object")
			}
			f.checkCalls([]string{"delete pending", "delete pending"})
		})
	}
}
