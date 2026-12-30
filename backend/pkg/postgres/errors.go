package postgres

import (
	"errors"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalidMaxConns           = errors.New("postgres: MaxConns must be positive")
	ErrInvalidMinIdleConns       = errors.New("postgres: MinIdleConns must be between zero and MaxConns")
	ErrInvalidConnectionDuration = errors.New("postgres: connection durations must be positive")
	ErrInvalidDSN                = errors.New("postgres: invalid connection configuration")
	ErrPoolUnavailable           = errors.New("postgres: pool unavailable")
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

// ConnectionUnavailable reports PostgreSQL connection and network failures.
func ConnectionUnavailable(err error) bool {
	if errors.Is(err, ErrPoolUnavailable) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
	}
	var networkErr *net.OpError
	return errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
