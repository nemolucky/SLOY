package domain

import (
	"time"

	"github.com/google/uuid"
)

type Session struct {
	ID               uuid.UUID
	AccountID        uuid.UUID
	RefreshTokenHash Secret
	CSRFToken        Secret
	CreatedAt        time.Time
	LastRefreshedAt  time.Time
	ExpiresAt        time.Time
}

func (s Session) IsExpired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}
