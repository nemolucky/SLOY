package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrImageNotReady   = errors.New("image not ready")
	ErrImageReferenced = errors.New("image is referenced")
)

type PublicImageEntry struct {
	ID           uuid.UUID
	ContentType  string
	SizeBytes    int64
	CreatedAt    time.Time
	IsReferenced bool
}
