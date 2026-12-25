package domain

import (
	"time"

	"github.com/google/uuid"
)

type Account struct {
	AuthVersion  int64
	ID           uuid.UUID
	Email        *string
	Role         Role
	Status       Status
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    *time.Time
	AnonymizedAt *time.Time
}

func (a Account) IsActive() bool { return a.Status == StatusActive }

func (a Account) IsBlocked() bool { return a.Status == StatusBlocked }

func (a Account) IsDeleted() bool { return a.DeletedAt != nil }

func (a Account) IsAnonymized() bool { return a.AnonymizedAt != nil }

func (a Account) CanAuthenticate() bool {
	return a.IsActive() && !a.IsDeleted() && !a.IsAnonymized()
}

func (a Account) CanRestore(now time.Time, gracePeriod time.Duration) bool {
	return a.IsDeleted() && !a.IsAnonymized() && now.Before(a.DeletedAt.Add(gracePeriod))
}

func (a Account) IsAnonymizationDue(now time.Time, gracePeriod time.Duration) bool {
	return a.IsDeleted() && !a.IsAnonymized() && !now.Before(a.DeletedAt.Add(gracePeriod))
}
