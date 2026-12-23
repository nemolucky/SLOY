package postgres

import "errors"

var (
	ErrInvalidMaxConns           = errors.New("postgres: MaxConns must be positive")
	ErrInvalidMinIdleConns       = errors.New("postgres: MinIdleConns must be between zero and MaxConns")
	ErrInvalidConnectionDuration = errors.New("postgres: connection durations must be positive")
	ErrInvalidDSN                = errors.New("postgres: invalid connection configuration")
	ErrCreatePool                = errors.New("postgres: create pool")
)

// Error identifies a PostgreSQL initialization failure. Kind is a package error;
// Cause preserves the underlying error when it is safe to expose.
type Error struct {
	Kind  error
	Cause error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Kind.Error() + ": " + e.Cause.Error()
	}
	return e.Kind.Error()
}

func (e *Error) Is(target error) bool { return target == e.Kind }

func (e *Error) Unwrap() error { return e.Cause }
