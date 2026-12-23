package domain

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestPurposeAndTokenType(t *testing.T) {
	for _, tc := range []struct {
		value          string
		purpose, token bool
	}{
		{"register", true, false}, {"login", true, false}, {"delete", true, false}, {"restore", true, false},
		{"access", false, true}, {"refresh", false, true}, {"", false, false}, {"unknown", false, false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if OTPPurpose(tc.value).IsValid() != tc.purpose || TokenType(tc.value).IsValid() != tc.token {
				t.Fatal("incorrect type validation")
			}
		})
	}
}

func TestExpiration(t *testing.T) {
	expires := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	challenge := OTPChallenge{Purpose: OTPPurposeLogin, ExpiresAt: expires}
	session := Session{ExpiresAt: expires}
	for _, tc := range []struct {
		name    string
		offset  time.Duration
		expired bool
	}{
		{"before", -time.Nanosecond, false}, {"exactly", 0, true}, {"after", time.Nanosecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := expires.Add(tc.offset)
			if challenge.IsExpired(now) != tc.expired || session.IsExpired(now) != tc.expired {
				t.Fatal("incorrect expiration")
			}
			var want error
			if tc.expired {
				want = ErrOTPExpired
			}
			if err := challenge.Validate(now, OTPPurposeLogin, 3); !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

func TestOTPValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name              string
		purpose, expected OTPPurpose
		attempts, limit   int
		want              error
	}{
		{"below limit", OTPPurposeDelete, OTPPurposeDelete, 1, 2, nil},
		{"at limit", OTPPurposeDelete, OTPPurposeDelete, 2, 2, ErrOTPAttemptsExceeded},
		{"above limit", OTPPurposeDelete, OTPPurposeDelete, 3, 2, ErrOTPAttemptsExceeded},
		{"different purpose", OTPPurposeRestore, OTPPurposeLogin, 0, 2, ErrOTPPurposeMismatch},
		{"invalid purpose", "invalid", "invalid", 0, 2, ErrOTPPurposeMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			challenge := OTPChallenge{Purpose: tc.purpose, Attempts: tc.attempts, ExpiresAt: now.Add(time.Second)}
			if err := challenge.Validate(now, tc.expected, tc.limit); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSensitiveLogging(t *testing.T) {
	const raw = "private-test-value"
	for _, value := range []any{
		Secret(raw), OTPChallenge{CodeHash: raw}, Session{RefreshTokenHash: raw, CSRFToken: raw},
		TokenPair{AccessToken: raw, RefreshToken: raw},
	} {
		var out bytes.Buffer
		slog.New(slog.NewJSONHandler(&out, nil)).Info("test", "value", value)
		if strings.Contains(out.String(), raw) || strings.Contains(fmt.Sprintf("%v %+v %#v", value, value, value), raw) {
			t.Fatalf("formatted %T exposed a secret", value)
		}
	}
}
