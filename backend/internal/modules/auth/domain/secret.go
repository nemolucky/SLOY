package domain

import "log/slog"

type Secret string

func (Secret) String() string         { return "[REDACTED]" }
func (s Secret) GoString() string     { return s.String() }
func (s Secret) LogValue() slog.Value { return slog.StringValue(s.String()) }

func (OTPChallenge) LogValue() slog.Value { return slog.StringValue("OTPChallenge") }
func (Session) LogValue() slog.Value      { return slog.StringValue("Session") }
func (TokenPair) LogValue() slog.Value    { return slog.StringValue("TokenPair") }
