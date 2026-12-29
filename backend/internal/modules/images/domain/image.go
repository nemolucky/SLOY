package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusReady   Status = "ready"
	StatusDeleted Status = "deleted"
)

func (s Status) IsValid() bool {
	return s == StatusPending || s == StatusReady || s == StatusDeleted
}

type Visibility string

const (
	VisibilityPublic  Visibility = "public"
	VisibilityPrivate Visibility = "private"
)

func (v Visibility) IsValid() bool {
	return v == VisibilityPublic || v == VisibilityPrivate
}

var (
	ErrInvalidImage           = errors.New("invalid image")
	ErrInvalidImageTransition = errors.New("invalid image status transition")
	ErrImageNotFound          = errors.New("image not found")
)

type Image struct {
	ID              uuid.UUID
	UploadedBy      uuid.UUID
	ObjectKey       string
	ContentType     *string
	SizeBytes       *int64
	Visibility      Visibility
	Status          Status
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       *time.Time
	ObjectDeletedAt *time.Time
	UploadCompleted bool
}

func (i Image) Validate() error {
	if i.ID == uuid.Nil || i.UploadedBy == uuid.Nil || !i.Status.IsValid() || !i.Visibility.IsValid() || !validText(i.ObjectKey) {
		return ErrInvalidImage
	}
	if (i.Status == StatusDeleted) != (i.DeletedAt != nil) ||
		(i.UploadCompleted && i.Status == StatusPending) ||
		(i.ObjectDeletedAt != nil && (i.DeletedAt == nil || !i.UploadCompleted || i.ObjectDeletedAt.Before(*i.DeletedAt))) {
		return ErrInvalidImage
	}
	if i.ContentType != nil && !validText(*i.ContentType) {
		return ErrInvalidImage
	}
	if i.SizeBytes != nil && *i.SizeBytes <= 0 {
		return ErrInvalidImage
	}
	if i.Status == StatusReady {
		if i.ContentType == nil || i.SizeBytes == nil {
			return ErrInvalidImage
		}
		return ValidateReadyMetadata(*i.ContentType, *i.SizeBytes)
	}
	return nil
}

// ValidateReadyMetadata checks the persisted metadata of a ready image.
func ValidateReadyMetadata(contentType string, sizeBytes int64) error {
	if sizeBytes <= 0 || (contentType != "image/jpeg" && contentType != "image/png") {
		return ErrInvalidImage
	}
	return nil
}

func validText(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) == -1
}

func (i *Image) MarkReady(contentType string, sizeBytes int64, at time.Time) error {
	if i.Status != StatusPending {
		return ErrInvalidImageTransition
	}
	next := *i
	next.Status = StatusReady
	next.UploadCompleted = true
	next.ContentType = &contentType
	next.SizeBytes = &sizeBytes
	next.UpdatedAt = at
	if err := next.Validate(); err != nil {
		return err
	}
	*i = next
	return nil
}

func (i *Image) Delete(at time.Time) error {
	switch i.Status {
	case StatusDeleted:
		return nil
	case StatusPending, StatusReady:
		if err := i.Validate(); err != nil {
			return err
		}
		i.Status = StatusDeleted
		i.DeletedAt = &at
		i.UpdatedAt = at
		return nil
	default:
		return ErrInvalidImageTransition
	}
}
