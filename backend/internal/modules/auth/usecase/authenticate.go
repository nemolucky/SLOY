package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) Authenticate(ctx context.Context, accessToken domain.Secret) (*domain.Principal, error) {
	principal, _, err := r.authenticateAccess(ctx, accessToken)
	return principal, err
}

func (r *UseCase) authenticateAccess(ctx context.Context, accessToken domain.Secret) (*domain.Principal, *domain.Session, error) {
	if accessToken == "" {
		return nil, nil, domain.ErrInvalidToken
	}
	v := r.verification
	if v.Tokens == nil || v.Sessions == nil || v.Accounts == nil {
		return nil, nil, ErrVerificationUnavailable
	}
	now := time.Now()
	claims, err := v.Tokens.ValidateAccessToken(accessToken, now)
	if err != nil {
		return nil, nil, err
	}
	if claims == nil || claims.AccountID == uuid.Nil || claims.SessionID == uuid.Nil {
		return nil, nil, domain.ErrInvalidToken
	}
	if claims.Type != domain.TokenTypeAccess {
		return nil, nil, domain.ErrInvalidTokenType
	}
	if !claims.ExpiresAt.After(now) {
		return nil, nil, domain.ErrTokenExpired
	}
	return r.authenticatedSession(ctx, claims)
}

func (r *UseCase) authenticatedSession(ctx context.Context, claims *domain.TokenClaims) (*domain.Principal, *domain.Session, error) {
	session, err := r.sessionForAccount(ctx, claims.AccountID, claims.SessionID)
	if err != nil {
		return nil, nil, err
	}
	account, err := r.accountForSession(ctx, session)
	if err != nil {
		return nil, nil, err
	}
	// Reject a session or access token that expired during the store reads.
	now := time.Now()
	if session.IsExpired(now) {
		return nil, nil, domain.ErrSessionExpired
	}
	if !claims.ExpiresAt.After(now) {
		return nil, nil, domain.ErrTokenExpired
	}
	return &domain.Principal{AccountID: account.ID, SessionID: session.ID, Role: account.Role, AuthVersion: account.AuthVersion}, session, nil
}

func (r *UseCase) accountForSession(ctx context.Context, session *domain.Session) (*accounts.Account, error) {
	if r.verification.Accounts == nil {
		return nil, ErrVerificationUnavailable
	}
	account, err := r.verification.Accounts.GetByID(ctx, session.AccountID)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, ErrAccountUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate: read account: %w", err)
	}
	if account == nil || account.ID != session.AccountID || account.IsDeleted() || account.IsAnonymized() {
		return nil, ErrAccountUnavailable
	}
	if account.IsBlocked() {
		return nil, accounts.ErrAccountBlocked
	}
	if !account.CanAuthenticate() {
		return nil, ErrAccountUnavailable
	}
	if !session.MatchesAuthVersion(account.AuthVersion) {
		return nil, domain.ErrSessionNotFound
	}
	return account, nil
}

func (r *UseCase) sessionForAccount(ctx context.Context, accountID, sessionID uuid.UUID) (*domain.Session, error) {
	if r.verification.Sessions == nil {
		return nil, ErrVerificationUnavailable
	}
	session, err := r.verification.Sessions.GetByID(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("auth: read session: %w", err)
	}
	if session == nil {
		return nil, domain.ErrSessionNotFound
	}
	if session.ID != sessionID || session.AccountID != accountID {
		return nil, domain.ErrSessionAccountMismatch
	}
	if session.IsExpired(time.Now()) {
		return nil, domain.ErrSessionExpired
	}
	return session, nil
}
