package domain

import (
	"time"

	"github.com/google/uuid"
)

type Session struct {
	AuthVersion      int64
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

func (s Session) MatchesAuthVersion(version int64) bool {
	return version > 0 && s.AuthVersion == version
}
