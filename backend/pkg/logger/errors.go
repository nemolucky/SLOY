package logger

import "errors"

var (
	ErrInvalidLevel  = errors.New("logger: invalid log level")
	ErrInvalidFormat = errors.New("logger: format must be json or text")
)
