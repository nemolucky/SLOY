package shared

import "errors"

var ErrPostgresUnavailable = errors.New("shared: PostgreSQL unavailable")
