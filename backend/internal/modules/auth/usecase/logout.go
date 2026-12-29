package usecase

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
)

func (r *UseCase) Logout(ctx context.Context, input LogoutInput) error {

	now := time.Now().UTC()
	claims, err := r.deps.Tokens.ValidateRefreshToken(input.RefreshToken, now)
	if err != nil {
		return err
	}
	if claims == nil || claims.AccountID == uuid.Nil || claims.SessionID == uuid.Nil {
		return domain.ErrInvalidToken
	}
	if claims.Type != domain.TokenTypeRefresh {
		return domain.ErrInvalidTokenType
	}
	if !claims.ExpiresAt.After(now) {
		return domain.ErrTokenExpired
	}

	session, err := r.deps.Sessions.GetByID(ctx, claims.SessionID)
	if errors.Is(err, domain.ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("logout: read session: %w", err)
	}
	if session == nil {
		return domain.ErrSessionNotFound
	}
	if session.ID != claims.SessionID || session.AccountID != claims.AccountID {
		return domain.ErrSessionAccountMismatch
	}
	if input.CSRFToken == "" || session.CSRFToken == "" ||
		subtle.ConstantTimeCompare([]byte(input.CSRFToken), []byte(session.CSRFToken)) != 1 {
		return domain.ErrInvalidCSRFToken
	}

	err = r.deps.Sessions.RevokeAuthenticated(ctx, claims.SessionID, claims.AccountID,
		token.HashRefreshToken(input.RefreshToken), input.CSRFToken)
	if err != nil {
		return fmt.Errorf("logout: revoke session: %w", err)
	}
	return nil
}
