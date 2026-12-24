package domain

import "errors"

var (
	ErrInvalidOTP           = errors.New("invalid OTP")
	ErrOTPExpired           = errors.New("OTP expired")
	ErrOTPAttemptsExceeded  = errors.New("OTP attempts exceeded")
	ErrOTPPurposeMismatch   = errors.New("OTP purpose mismatch")
	ErrOTPChallengeNotFound = errors.New("OTP challenge not found")
	ErrSessionNotFound      = errors.New("session not found")
	ErrSessionExpired       = errors.New("session expired")
	ErrInvalidToken         = errors.New("invalid token")
	ErrTokenExpired         = errors.New("token expired")
	ErrInvalidTokenType     = errors.New("invalid token type")
	ErrRefreshTokenMismatch = errors.New("refresh token does not match the current session")
	ErrRefreshTokenReused   = errors.New("refresh token reused")
	ErrInvalidCSRFToken     = errors.New("invalid CSRF token")
	ErrRateLimitExceeded    = errors.New("rate limit exceeded")
)

var (
	ErrOTPChallengeAlreadyExists = errors.New("OTP challenge already exists")
	ErrOTPBindingMismatch        = errors.New("OTP account or session binding mismatch")
)

var (
	ErrSessionAlreadyExists   = errors.New("session already exists")
	ErrSessionAccountMismatch = errors.New("session belongs to a different account")
)
