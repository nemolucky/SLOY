package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

func pendingImage() domain.Image {
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	return domain.Image{ID: uuid.New(), UploadedBy: uuid.New(), ObjectKey: "images/example", Visibility: domain.VisibilityPrivate, Status: domain.StatusPending, CreatedAt: at, UpdatedAt: at}
}

func TestImageValidate(t *testing.T) {
	jpeg, png, webp, blank := "image/jpeg", "image/png", "image/webp", " "
	positive, zero, negative := int64(123), int64(0), int64(-1)
	for _, tc := range []struct {
		name   string
		change func(*domain.Image)
		want   error
	}{
		{"pending with nullable metadata", func(*domain.Image) {}, nil},
		{"pending with size only", func(i *domain.Image) { i.SizeBytes = &positive }, nil},
		{"pending with content type only", func(i *domain.Image) { i.ContentType = &jpeg }, nil},
		{"ready JPEG", func(i *domain.Image) { i.Status = domain.StatusReady; i.ContentType = &jpeg; i.SizeBytes = &positive }, nil},
		{"ready PNG public", func(i *domain.Image) {
			i.Status = domain.StatusReady
			i.Visibility = domain.VisibilityPublic
			i.ContentType = &png
			i.SizeBytes = &positive
		}, nil},
		{"deleted with nullable metadata", func(i *domain.Image) { i.Status = domain.StatusDeleted; i.DeletedAt = &i.UpdatedAt }, nil},
		{"zero ID", func(i *domain.Image) { i.ID = uuid.Nil }, domain.ErrInvalidImage},
		{"zero uploader", func(i *domain.Image) { i.UploadedBy = uuid.Nil }, domain.ErrInvalidImage},
		{"empty key", func(i *domain.Image) { i.ObjectKey = "" }, domain.ErrInvalidImage},
		{"blank key", func(i *domain.Image) { i.ObjectKey = "  " }, domain.ErrInvalidImage},
		{"control in key", func(i *domain.Image) { i.ObjectKey = "image\nkey" }, domain.ErrInvalidImage},
		{"invalid UTF-8 key", func(i *domain.Image) { i.ObjectKey = "image\xff" }, domain.ErrInvalidImage},
		{"unknown status", func(i *domain.Image) { i.Status = "other" }, domain.ErrInvalidImage},
		{"unknown visibility", func(i *domain.Image) { i.Visibility = "other" }, domain.ErrInvalidImage},
		{"blank content type", func(i *domain.Image) { i.ContentType = &blank }, domain.ErrInvalidImage},
		{"unsupported ready MIME", func(i *domain.Image) { i.Status = domain.StatusReady; i.ContentType = &webp; i.SizeBytes = &positive }, domain.ErrInvalidImage},
		{"zero size", func(i *domain.Image) { i.SizeBytes = &zero }, domain.ErrInvalidImage},
		{"negative size", func(i *domain.Image) { i.SizeBytes = &negative }, domain.ErrInvalidImage},
		{"ready without content type", func(i *domain.Image) { i.Status = domain.StatusReady; i.SizeBytes = &positive }, domain.ErrInvalidImage},
		{"ready without size", func(i *domain.Image) { i.Status = domain.StatusReady; i.ContentType = &jpeg }, domain.ErrInvalidImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := pendingImage()
			tc.change(&img)
			if err := img.Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestImageLifecycle(t *testing.T) {
	pending := pendingImage()
	ready := pending
	readyAt := pending.CreatedAt.Add(time.Second)
	if err := ready.MarkReady("image/png", 123, readyAt); err != nil {
		t.Fatal(err)
	}
	if ready.Status != domain.StatusReady || ready.ContentType == nil || *ready.ContentType != "image/png" || ready.SizeBytes == nil || *ready.SizeBytes != 123 || ready.UpdatedAt != readyAt ||
		ready.ID != pending.ID || ready.UploadedBy != pending.UploadedBy || ready.ObjectKey != pending.ObjectKey || ready.Visibility != pending.Visibility || ready.CreatedAt != pending.CreatedAt {
		t.Fatalf("unexpected ready state: %+v", ready)
	}
	for _, original := range []domain.Image{pending, ready} {
		t.Run(string(original.Status)+" to deleted", func(t *testing.T) {
			img := original
			deletedAt := readyAt.Add(time.Second)
			if err := img.Delete(deletedAt); err != nil {
				t.Fatal(err)
			}
			want := original
			want.Status = domain.StatusDeleted
			want.DeletedAt = img.DeletedAt
			if img.DeletedAt == nil || !img.DeletedAt.Equal(deletedAt) {
				t.Fatal("missing deleted timestamp")
			}
			want.UpdatedAt = deletedAt
			if img != want {
				t.Fatalf("unexpected deleted state: %+v", img)
			}
			if err := img.Delete(deletedAt.Add(time.Second)); err != nil || img != want {
				t.Fatalf("repeat delete: %+v, %v", img, err)
			}
			if err := img.MarkReady("image/png", 123, deletedAt.Add(time.Second)); !errors.Is(err, domain.ErrInvalidImageTransition) || img != want {
				t.Fatalf("deleted image restored or changed: %+v, %v", img, err)
			}
		})
	}
	before := ready
	if err := ready.MarkReady("image/jpeg", 456, readyAt.Add(time.Second)); !errors.Is(err, domain.ErrInvalidImageTransition) || ready != before {
		t.Fatalf("ready image finalized twice: %+v, %v", ready, err)
	}
}

func TestImageFailedTransitionsKeepOriginal(t *testing.T) {
	for _, tc := range []struct {
		mime string
		size int64
	}{
		{"image/webp", 123}, {"", 123}, {"image/jpeg", 0}, {"image/png", -1},
	} {
		img := pendingImage()
		before := img
		err := img.MarkReady(tc.mime, tc.size, img.UpdatedAt.Add(time.Second))
		if !errors.Is(err, domain.ErrInvalidImage) || img != before {
			t.Fatalf("MarkReady(%q, %d) = %v, image changed: %t", tc.mime, tc.size, err, img != before)
		}
	}
	for _, tc := range []struct {
		status domain.Status
		want   error
	}{
		{domain.StatusPending, domain.ErrInvalidImage}, {"unknown", domain.ErrInvalidImageTransition},
	} {
		img := pendingImage()
		img.ObjectKey = ""
		img.Status = tc.status
		before := img
		if err := img.Delete(img.UpdatedAt.Add(time.Second)); !errors.Is(err, tc.want) || img != before {
			t.Fatalf("Delete() = %v, image changed: %t", err, img != before)
		}
	}
}
