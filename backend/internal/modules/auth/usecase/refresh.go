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

func (r *UseCase) Refresh(ctx context.Context, input RefreshInput) (*domain.TokenPair, error) {
	v := r.verification
	if v.Tokens == nil || v.Sessions == nil || v.Accounts == nil {
		return nil, ErrVerificationUnavailable
	}
	now := time.Now().UTC()
	claims, err := v.Tokens.ValidateRefreshToken(input.RefreshToken, now)
	if err != nil {
		return nil, err
	}
	if claims == nil || claims.AccountID == uuid.Nil || claims.SessionID == uuid.Nil || claims.TokenID == nil || *claims.TokenID == uuid.Nil {
		return nil, domain.ErrInvalidToken
	}
	if claims.Type != domain.TokenTypeRefresh {
		return nil, domain.ErrInvalidTokenType
	}
	if !claims.ExpiresAt.After(now) {
		return nil, domain.ErrTokenExpired
	}

	session, err := v.Sessions.GetByID(ctx, claims.SessionID)
	if err != nil {
		return nil, fmt.Errorf("refresh: read session: %w", err)
	}
	if session == nil {
		return nil, domain.ErrSessionNotFound
	}
	if session.ID != claims.SessionID || session.AccountID != claims.AccountID {
		return nil, domain.ErrSessionAccountMismatch
	}
	if session.IsExpired(time.Now()) {
		return nil, domain.ErrSessionExpired
	}
	if input.CSRFToken == "" || session.CSRFToken == "" ||
		subtle.ConstantTimeCompare([]byte(input.CSRFToken), []byte(session.CSRFToken)) != 1 {
		return nil, domain.ErrInvalidCSRFToken
	}

	account, err := r.activeAccount(ctx, claims.AccountID)
	if errors.Is(err, ErrAccountUnavailable) {
		return nil, r.revokeFailedSession(ctx, *session, err)
	}
	if err != nil {
		return nil, fmt.Errorf("refresh: read account: %w", err)
	}

	if !session.MatchesAuthVersion(account.AuthVersion) {
		return nil, r.revokeFailedSession(ctx, *session, domain.ErrSessionNotFound)
	}
	issuedAt := time.Now().UTC().Truncate(time.Second)
	role := account.Role
	pair, err := v.Tokens.IssueTokenPair(account.ID, session.ID, role, issuedAt)
	if err != nil {
		return nil, fmt.Errorf("refresh: issue JWT: %w", err)
	}
	if pair == nil {
		return nil, domain.ErrInvalidToken
	}
	next, err := v.Tokens.ValidateRefreshToken(pair.RefreshToken, issuedAt)
	if err != nil {
		return nil, fmt.Errorf("refresh: validate issued JWT: %w", err)
	}
	if next == nil || next.Type != domain.TokenTypeRefresh || next.AccountID != account.ID || next.SessionID != session.ID ||
		next.TokenID == nil || *next.TokenID == uuid.Nil || *next.TokenID == *claims.TokenID || !next.ExpiresAt.After(issuedAt) {
		return nil, domain.ErrInvalidToken
	}
	if err := v.Sessions.Rotate(ctx, SessionRotation{
		SessionID: session.ID, AccountID: account.ID, AuthVersion: session.AuthVersion, CurrentHash: token.HashRefreshToken(input.RefreshToken),
		NewHash: token.HashRefreshToken(pair.RefreshToken), CSRFToken: input.CSRFToken,
		RefreshedAt: issuedAt, ExpiresAt: next.ExpiresAt,
	}); err != nil {
		switch {
		case errors.Is(err, domain.ErrRefreshTokenReused), errors.Is(err, domain.ErrSessionNotFound),
			errors.Is(err, domain.ErrSessionExpired), errors.Is(err, domain.ErrSessionAccountMismatch), errors.Is(err, domain.ErrInvalidCSRFToken):
			return nil, err
		default:
			return nil, r.revokeFailedSession(ctx, *session, fmt.Errorf("refresh: rotate session: %w", err))
		}
	}

	latest, err := r.activeAccount(ctx, claims.AccountID)
	if err != nil {
		return nil, r.revokeFailedSession(ctx, *session, fmt.Errorf("refresh: recheck account: %w", err))
	}
	if latest.Role != role || !session.MatchesAuthVersion(latest.AuthVersion) {
		return nil, r.revokeFailedSession(ctx, *session, ErrAccountUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return nil, r.revokeFailedSession(ctx, *session, err)
	}
	return pair, nil
}
