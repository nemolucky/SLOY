package token

import (
	"encoding/json"

	jwtlib "github.com/golang-jwt/jwt/v5"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type wireClaims struct {
	jwtlib.RegisteredClaims
	SessionID string           `json:"sid"`
	Type      domain.TokenType `json:"type"`
	Role      *accounts.Role   `json:"role,omitempty"`
}

func (c *wireClaims) UnmarshalJSON(data []byte) error {
	var timestamps struct {
		IssuedAt  *int64 `json:"iat"`
		ExpiresAt *int64 `json:"exp"`
		NotBefore *int64 `json:"nbf"`
	}
	if err := json.Unmarshal(data, &timestamps); err != nil {
		return domain.ErrInvalidToken
	}
	type wireAlias wireClaims
	return json.Unmarshal(data, (*wireAlias)(c))
}
