package domain

import (
	"time"

	"github.com/google/uuid"
)

const OTPLength = 6

type OTPPurpose string

const (
	OTPPurposeRegister OTPPurpose = "register"
	OTPPurposeLogin    OTPPurpose = "login"
	OTPPurposeDelete   OTPPurpose = "delete"
	OTPPurposeRestore  OTPPurpose = "restore"
)

func (p OTPPurpose) IsValid() bool {
	switch p {
	case OTPPurposeRegister, OTPPurposeLogin, OTPPurposeDelete, OTPPurposeRestore:
		return true
	default:
		return false
	}
}

type OTPChallenge struct {
	AuthVersion int64
	ID          uuid.UUID
	Email       string
	Purpose     OTPPurpose
	AccountID   *uuid.UUID
	SessionID   *uuid.UUID
	CodeHash    Secret
	Attempts    int
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

func (c OTPChallenge) IsExpired(now time.Time) bool {
	return !now.Before(c.ExpiresAt)
}

func (c OTPChallenge) AttemptsExceeded(maxAttempts int) bool {
	return c.Attempts >= maxAttempts
}

func (c OTPChallenge) Validate(now time.Time, purpose OTPPurpose, maxAttempts int) error {
	switch {
	case !purpose.IsValid() || !c.Purpose.IsValid() || c.Purpose != purpose:
		return ErrOTPPurposeMismatch
	case c.IsExpired(now):
		return ErrOTPExpired
	case c.AttemptsExceeded(maxAttempts):
		return ErrOTPAttemptsExceeded
	default:
		return nil
	}
}
