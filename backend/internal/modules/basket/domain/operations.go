package domain

import "errors"

var (
	ErrInvalidArguments = errors.New("invalid basket arguments")
	ErrRevisionConflict = errors.New("basket revision conflict")
	ErrProductLimit     = errors.New("basket product limit exceeded")
	ErrQuantityLimit    = errors.New("basket quantity limit exceeded")
	ErrItemNotFound     = errors.New("basket item not found")
	ErrRedisUnavailable = errors.New("basket storage unavailable")
	ErrMutationUnknown  = errors.New("basket mutation outcome unknown")
	ErrCorruptedBasket  = errors.New("corrupted basket state")
)

type Mutation struct {
	Basket  Basket
	Changed bool
}

type CleanupResult uint8

const (
	Cleared CleanupResult = iota + 1
	AlreadyEmpty
	RevisionMismatch
)
