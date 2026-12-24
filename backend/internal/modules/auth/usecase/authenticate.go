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
	if accessToken == "" {
		return nil, domain.ErrInvalidToken
	}
	v := r.verification
	if v.Tokens == nil || v.Sessions == nil || v.Accounts == nil {
		return nil, ErrVerificationUnavailable
	}
	now := time.Now()
	claims, err := v.Tokens.ValidateAccessToken(accessToken, now)
	if err != nil {
		return nil, err
	}
	if claims == nil || claims.AccountID == uuid.Nil || claims.SessionID == uuid.Nil {
		return nil, domain.ErrInvalidToken
	}
	if claims.Type != domain.TokenTypeAccess {
		return nil, domain.ErrInvalidTokenType
	}
	if !claims.ExpiresAt.After(now) {
		return nil, domain.ErrTokenExpired
	}
	session, err := v.Sessions.GetByID(ctx, claims.SessionID)
	if err != nil {
		return nil, fmt.Errorf("authenticate: read session: %w", err)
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
	account, err := v.Accounts.GetByID(ctx, claims.AccountID)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, ErrAccountUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate: read account: %w", err)
	}
	if account == nil || account.ID != claims.AccountID || account.IsDeleted() || account.IsAnonymized() {
		return nil, ErrAccountUnavailable
	}
	if account.IsBlocked() {
		return nil, accounts.ErrAccountBlocked
	}
	if !account.CanAuthenticate() {
		return nil, ErrAccountUnavailable
	}
	// Reject a session or access token that expired during the store reads.
	now = time.Now()
	if session.IsExpired(now) {
		return nil, domain.ErrSessionExpired
	}
	if !claims.ExpiresAt.After(now) {
		return nil, domain.ErrTokenExpired
	}
	return &domain.Principal{AccountID: account.ID, SessionID: session.ID, Role: account.Role}, nil
}
