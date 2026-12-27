package usecase

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
)

func (r *UseCase) createSession(ctx context.Context, account *accounts.Account, email string) (*VerifyOutput, error) {
	if account.AuthVersion <= 0 {
		return nil, ErrAccountUnavailable
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("verify: create session ID: %w", err)
	}
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return nil, fmt.Errorf("verify: generate CSRF: %w", err)
	}
	csrf := domain.Secret(base64.RawURLEncoding.EncodeToString(bytes[:]))
	now := time.Now().UTC().Truncate(time.Second)
	v := r.verification
	pair, err := v.Tokens.IssueTokenPair(account.ID, id, account.Role, now)
	if err != nil {
		return nil, fmt.Errorf("verify: issue token pair: %w", err)
	}
	if pair == nil {
		return nil, domain.ErrInvalidToken
	}
	claims, err := v.Tokens.ValidateRefreshToken(pair.RefreshToken, now)
	if err != nil {
		return nil, fmt.Errorf("verify: validate issued refresh: %w", err)
	}
	if claims == nil || claims.AccountID != account.ID || claims.SessionID != id || !claims.ExpiresAt.After(now) {
		return nil, domain.ErrInvalidToken
	}
	session := domain.Session{AuthVersion: account.AuthVersion, ID: id, AccountID: account.ID, CSRFToken: csrf,
		RefreshTokenHash: token.HashRefreshToken(pair.RefreshToken), CreatedAt: now, LastRefreshedAt: now, ExpiresAt: claims.ExpiresAt}
	if err := v.Sessions.Create(ctx, session); err != nil {
		failure := fmt.Errorf("verify: store session: %w", err)
		if errors.Is(err, domain.ErrSessionAlreadyExists) {
			return nil, failure
		}
		return nil, r.revokeFailedSession(ctx, session, failure)
	}
	latest, err := r.authenticatableAccount(ctx, account.ID, email)
	if err == nil && (latest.Role != account.Role || !session.MatchesAuthVersion(latest.AuthVersion)) {
		err = ErrAccountUnavailable
	}
	if err != nil {
		return nil, r.revokeFailedSession(ctx, session, err)
	}
	return &VerifyOutput{Account: latest, TokenPair: *pair, CSRFToken: csrf}, nil
}

func (r *UseCase) revokeFailedSession(ctx context.Context, session domain.Session, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := r.verification.Sessions.Revoke(cleanup, session.ID, session.AccountID); err != nil {
		return errors.Join(cause, fmt.Errorf("auth: revoke session after failure: %w", err))
	}
	return cause
}
