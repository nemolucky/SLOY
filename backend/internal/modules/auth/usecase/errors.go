package usecase

import (
	"errors"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

var (
	ErrInvalidEmail           = errors.New("auth: invalid email")
	ErrOTPDeliveryUnavailable = errors.New("auth: OTP delivery unavailable")
	ErrInvalidClientIP        = errors.New("auth: invalid client IP")
)

type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return domain.ErrRateLimitExceeded.Error() }
func (e *RateLimitError) Unwrap() error { return domain.ErrRateLimitExceeded }

var (
	ErrInvalidVerificationInput = errors.New("auth: invalid challenge ID or OTP format")
	ErrVerificationUnavailable  = errors.New("auth: verification dependencies are unavailable")
	ErrAccountUnavailable       = errors.New("auth: account cannot authenticate")
)

var ErrDependencyUnavailable = errors.New("auth: dependency unavailable")
