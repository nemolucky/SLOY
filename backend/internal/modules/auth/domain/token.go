package domain

import (
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

type TokenType string

const (
	TokenTypeAccess  TokenType = "access"
	TokenTypeRefresh TokenType = "refresh"
)

func (t TokenType) IsValid() bool {
	return t == TokenTypeAccess || t == TokenTypeRefresh
}

// TokenClaims represents claims after decoding. The JWT manager verifies issuer and audience.
type TokenClaims struct {
	AccountID uuid.UUID // sub
	SessionID uuid.UUID // sid
	Type      TokenType
	Role      *accounts.Role // access only
	TokenID   *uuid.UUID     // jti, refresh only
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type TokenPair struct {
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	AccessToken      Secret
	RefreshToken     Secret
}
