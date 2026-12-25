package usecase

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
)

func (r *UseCase) ValidateCSRF(ctx context.Context, accountID, sessionID uuid.UUID, csrfToken domain.Secret) error {
	if csrfToken == "" {
		return domain.ErrInvalidCSRFToken
	}
	session, err := r.sessionForAccount(ctx, accountID, sessionID)
	if err != nil {
		return err
	}
	if _, err := r.accountForSession(ctx, session); err != nil {
		return err
	}
	if session.IsExpired(time.Now()) {
		return domain.ErrSessionExpired
	}
	if session.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(csrfToken), []byte(session.CSRFToken)) != 1 {
		return domain.ErrInvalidCSRFToken
	}
	return nil
}

func (r *UseCase) GetCSRFToken(ctx context.Context, accessToken, refreshToken domain.Secret) (domain.Secret, error) {
	if accessToken != "" {
		_, session, err := r.authenticateAccess(ctx, accessToken)
		switch {
		case err == nil:
			return sessionCSRFToken(session)
		case !errors.Is(err, domain.ErrTokenExpired):
			return "", err
		}
	}
	if refreshToken == "" {
		return "", domain.ErrInvalidToken
	}
	v := r.verification
	if v.Tokens == nil || v.Accounts == nil {
		return "", ErrVerificationUnavailable
	}
	claims, err := v.Tokens.ValidateRefreshToken(refreshToken, time.Now())
	if err != nil {
		return "", err
	}
	if claims == nil || claims.AccountID == uuid.Nil || claims.SessionID == uuid.Nil ||
		claims.TokenID == nil || *claims.TokenID == uuid.Nil {
		return "", domain.ErrInvalidToken
	}
	if claims.Type != domain.TokenTypeRefresh {
		return "", domain.ErrInvalidTokenType
	}
	if !claims.ExpiresAt.After(time.Now()) {
		return "", domain.ErrTokenExpired
	}
	_, session, err := r.authenticatedSession(ctx, claims)
	if err != nil {
		return "", err
	}
	if subtle.ConstantTimeCompare([]byte(token.HashRefreshToken(refreshToken)), []byte(session.RefreshTokenHash)) != 1 {
		return "", domain.ErrInvalidToken
	}
	return sessionCSRFToken(session)
}

func sessionCSRFToken(session *domain.Session) (domain.Secret, error) {
	if session.CSRFToken == "" {
		return "", domain.ErrSessionNotFound
	}
	return session.CSRFToken, nil
}
