package token

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/pkg/jwt"
)

type Manager struct {
	access, refresh       *jwt.HS256
	accessTTL, refreshTTL time.Duration
	issuer, audience      string
}

func NewManager(accessSecret, refreshSecret, issuer, audience string, accessTTL, refreshTTL time.Duration) (*Manager, error) {
	accessKey, accessErr := base64.StdEncoding.Strict().DecodeString(accessSecret)
	refreshKey, refreshErr := base64.StdEncoding.Strict().DecodeString(refreshSecret)
	if accessErr != nil || refreshErr != nil || bytes.Equal(accessKey, refreshKey) {
		return nil, fmt.Errorf("auth: expected distinct Base64 JWT secrets")
	}
	if accessTTL < time.Second || refreshTTL < time.Second {
		return nil, fmt.Errorf("auth: JWT TTLs must be at least one second")
	}
	access, err := jwt.NewHS256(accessKey, issuer, audience)
	if err != nil {
		return nil, err
	}
	refresh, err := jwt.NewHS256(refreshKey, issuer, audience)
	if err != nil {
		return nil, err
	}
	return &Manager{access: access, refresh: refresh, issuer: issuer, audience: audience, accessTTL: accessTTL, refreshTTL: refreshTTL}, nil
}

func (m *Manager) IssueTokenPair(accountID, sessionID uuid.UUID, role accounts.Role, now time.Time) (domain.TokenPair, error) {
	if accountID == uuid.Nil || sessionID == uuid.Nil || !validRole(role) {
		return domain.TokenPair{}, domain.ErrInvalidToken
	}
	jti, err := uuid.NewRandom()
	if err != nil {
		return domain.TokenPair{}, fmt.Errorf("auth: generate refresh token ID: %w", err)
	}
	claims := wireClaims{RegisteredClaims: jwtlib.RegisteredClaims{
		Issuer: m.issuer, Audience: jwtlib.ClaimStrings{m.audience},
		Subject: accountID.String(), IssuedAt: jwtlib.NewNumericDate(now),
		ExpiresAt: jwtlib.NewNumericDate(now.Add(m.accessTTL)),
	}, SessionID: sessionID.String(), Type: domain.TokenTypeAccess, Role: &role}
	access, err := m.access.Sign(claims)
	if err != nil {
		return domain.TokenPair{}, fmt.Errorf("auth: sign access token")
	}
	claims.Type = domain.TokenTypeRefresh
	claims.Role = nil
	claims.ID = jti.String()
	claims.ExpiresAt = jwtlib.NewNumericDate(now.Add(m.refreshTTL))
	refresh, err := m.refresh.Sign(claims)
	if err != nil {
		return domain.TokenPair{}, fmt.Errorf("auth: sign refresh token")
	}
	return domain.TokenPair{AccessToken: domain.Secret(access), RefreshToken: domain.Secret(refresh)}, nil
}

func (m *Manager) ValidateAccessToken(raw domain.Secret, now time.Time) (domain.TokenClaims, error) {
	return validate(m.access, raw, domain.TokenTypeAccess, now)
}

func (m *Manager) ValidateRefreshToken(raw domain.Secret, now time.Time) (domain.TokenClaims, error) {
	return validate(m.refresh, raw, domain.TokenTypeRefresh, now)
}

func validate(codec *jwt.HS256, raw domain.Secret, expected domain.TokenType, now time.Time) (domain.TokenClaims, error) {
	var claims wireClaims
	if err := codec.Verify(string(raw), &claims, now); err != nil {
		if errors.Is(err, jwt.ErrExpired) {
			return domain.TokenClaims{}, domain.ErrTokenExpired
		}
		return domain.TokenClaims{}, domain.ErrInvalidToken
	}
	if claims.Type != expected {
		return domain.TokenClaims{}, domain.ErrInvalidTokenType
	}
	accountID, accountErr := uuid.Parse(claims.Subject)
	sessionID, sessionErr := uuid.Parse(claims.SessionID)
	if accountErr != nil || sessionErr != nil || accountID == uuid.Nil || sessionID == uuid.Nil {
		return domain.TokenClaims{}, domain.ErrInvalidToken
	}
	result := domain.TokenClaims{AccountID: accountID, SessionID: sessionID, Type: claims.Type,
		IssuedAt: claims.IssuedAt.Time, ExpiresAt: claims.ExpiresAt.Time}
	if expected == domain.TokenTypeAccess {
		if claims.Role == nil || !validRole(*claims.Role) {
			return domain.TokenClaims{}, domain.ErrInvalidToken
		}
		result.Role = claims.Role
	} else {
		tokenID, err := uuid.Parse(claims.ID)
		if err != nil || tokenID == uuid.Nil || claims.Role != nil {
			return domain.TokenClaims{}, domain.ErrInvalidToken
		}
		result.TokenID = &tokenID
	}
	return result, nil
}

func validRole(role accounts.Role) bool {
	return role == accounts.RoleCustomer || role == accounts.RoleAdmin
}
