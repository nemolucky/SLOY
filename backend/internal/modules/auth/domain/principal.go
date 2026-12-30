package domain

import (
	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

type Principal struct {
	AccountID   uuid.UUID
	SessionID   uuid.UUID
	Role        accounts.Role
	AuthVersion int64
}
