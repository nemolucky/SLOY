package domain

import "errors"

var (
	ErrAccountNotFound      = errors.New("account not found")
	ErrAccountAlreadyExists = errors.New("account already exists")
	ErrAccountBlocked       = errors.New("account blocked")
	ErrAccountDeleted       = errors.New("account deleted")
	ErrAccountAnonymized    = errors.New("account anonymized")
	ErrRestorePeriodExpired = errors.New("account restoration period expired")
)

// ErrAccountStateConflict indicates that an account does not meet the conditions for a transition.
var ErrAccountStateConflict = errors.New("account state does not allow transition")
