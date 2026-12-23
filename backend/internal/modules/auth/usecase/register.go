package usecase

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) Register(ctx context.Context, input RegisterInput) (*RegisterOutput, error) {
	email, err := canonicalEmail(input.Email)
	if err != nil {
		return nil, err
	}
	if !input.IP.IsValid() || input.IP.Zone() != "" {
		return nil, ErrInvalidClientIP
	}
	wait, err := r.limiter.Reserve(ctx, email, input.IP.Unmap(), r.config.Limits)
	if errors.Is(err, domain.ErrRateLimitExceeded) {
		return nil, &RateLimitError{RetryAfter: wait}
	}
	if err != nil {
		return nil, fmt.Errorf("register: reserve OTP delivery: %w", err)
	}
	occupied, err := r.accounts.EmailExists(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("register: check email occupancy: %w", err)
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("register: create challenge ID: %w", err)
	}
	output := &RegisterOutput{
		ChallengeID: id,
		ExpiresIn:   ceilSeconds(r.config.OTPTTL),
		ResendAfter: ceilSeconds(r.config.Limits.Cooldown),
	}
	if occupied {
		return output, nil
	}

	code, err := r.generate(r.config.OTPLength)
	if err != nil {
		return nil, fmt.Errorf("register: generate OTP: %w", err)
	}
	now := time.Now().UTC()
	challenge := domain.OTPChallenge{
		ID: id, Email: email, Purpose: domain.OTPPurposeRegister, CodeHash: r.hash(id, code),
		CreatedAt: now, ExpiresAt: now.Add(r.config.OTPTTL),
	}
	if err := r.challenges.Create(ctx, challenge, r.config.OTPTTL); err != nil {
		return nil, fmt.Errorf("register: save OTP challenge: %w", err)
	}
	if err := r.mailer.SendRegistrationOTP(ctx, email, code); err != nil {
		sendErr := fmt.Errorf("register: send OTP: %w", err)
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if cleanupErr := r.challenges.Delete(cleanup, id); cleanupErr != nil {
			return nil, errors.Join(sendErr, fmt.Errorf("register: remove OTP challenge: %w", cleanupErr))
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
