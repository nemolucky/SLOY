package usecase

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) reserveOTP(ctx context.Context, rawEmail string, ip netip.Addr) (string, error) {
	email, err := canonicalEmail(rawEmail)
	if err != nil {
		return "", err
	}
	if !ip.IsValid() || ip.Zone() != "" {
		return "", ErrInvalidClientIP
	}
	wait, err := r.deps.Limiter.Reserve(ctx, email, ip.Unmap(), r.config.OTPLimits)
	if errors.Is(err, domain.ErrRateLimitExceeded) {
		return "", &RateLimitError{RetryAfter: wait}
	}
	if err != nil {
		return "", fmt.Errorf("%w: reserve OTP delivery: %w", ErrOTPDeliveryUnavailable, err)
	}
	return email, nil
}

func (r *UseCase) challengeResponse() (*RegisterOutput, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("auth: create challenge ID: %w", err)
	}
	return &RegisterOutput{
		ChallengeID: id,
		ExpiresIn:   ceilSeconds(r.config.OTPTTL),
		ResendAfter: ceilSeconds(r.config.OTPLimits.Cooldown),
	}, nil
}

func (r *UseCase) issueOTP(ctx context.Context, email string, purpose domain.OTPPurpose, account *accounts.Account, sessionID *uuid.UUID) (*RegisterOutput, error) {
	output, err := r.challengeResponse()
	if err != nil {
		return nil, err
	}
	id := output.ChallengeID
	code, err := r.deps.GenerateOTP(r.config.OTPLength)
	if err != nil {
		return nil, fmt.Errorf("auth: generate OTP: %w", err)
	}
	now := time.Now().UTC()
	challenge := domain.OTPChallenge{
		ID: id, Email: email, Purpose: purpose, SessionID: sessionID, CodeHash: r.deps.HashOTP(id, code),
		CreatedAt: now, ExpiresAt: now.Add(r.config.OTPTTL),
	}
	if account != nil {
		challenge.AccountID = &account.ID
		challenge.AuthVersion = account.AuthVersion
	}
	if err := r.deps.Challenges.Create(ctx, challenge, r.config.OTPTTL); err != nil {
		return nil, fmt.Errorf("%w: save OTP challenge: %w", ErrOTPDeliveryUnavailable, err)
	}
	if err := r.deps.Mailer.SendOTP(ctx, email, purpose, code); err != nil {
		sendErr := fmt.Errorf("%w: send OTP: %w", ErrOTPDeliveryUnavailable, err)
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if cleanupErr := r.deps.Challenges.Delete(cleanup, id); cleanupErr != nil {
			return nil, errors.Join(sendErr, fmt.Errorf("auth: remove OTP challenge: %w", cleanupErr))
		}
		return nil, sendErr
	}
	return output, nil
}

func canonicalEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if len(email) > 254 {
		return "", ErrInvalidEmail
	}
	for _, c := range email {
		if c <= ' ' || c >= 127 {
			return "", ErrInvalidEmail
		}
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Name != "" || parsed.Address != email {
		return "", ErrInvalidEmail
	}
	return strings.ToLower(email), nil
}

func ceilSeconds(d time.Duration) int64 {
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	return seconds
}
