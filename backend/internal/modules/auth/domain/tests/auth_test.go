package domain_test

import (
	"bytes"
	"errors"
	"fmt"
	domain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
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
			if domain.OTPPurpose(tc.value).IsValid() != tc.purpose || domain.TokenType(tc.value).IsValid() != tc.token {
				t.Fatal("incorrect type validation")
			}
		})
	}
}

func TestExpiration(t *testing.T) {
	expires := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	challenge := domain.OTPChallenge{Purpose: domain.OTPPurposeLogin, ExpiresAt: expires}
	session := domain.Session{ExpiresAt: expires}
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
				want = domain.ErrOTPExpired
			}
			if err := challenge.Validate(now, domain.OTPPurposeLogin, 3); !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

func TestOTPValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name              string
		purpose, expected domain.OTPPurpose
		attempts, limit   int
		want              error
	}{
		{"below limit", domain.OTPPurposeDelete, domain.OTPPurposeDelete, 1, 2, nil},
		{"at limit", domain.OTPPurposeDelete, domain.OTPPurposeDelete, 2, 2, domain.ErrOTPAttemptsExceeded},
		{"above limit", domain.OTPPurposeDelete, domain.OTPPurposeDelete, 3, 2, domain.ErrOTPAttemptsExceeded},
		{"different purpose", domain.OTPPurposeRestore, domain.OTPPurposeLogin, 0, 2, domain.ErrOTPPurposeMismatch},
		{"invalid purpose", "invalid", "invalid", 0, 2, domain.ErrOTPPurposeMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			challenge := domain.OTPChallenge{Purpose: tc.purpose, Attempts: tc.attempts, ExpiresAt: now.Add(time.Second)}
			if err := challenge.Validate(now, tc.expected, tc.limit); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSensitiveLogging(t *testing.T) {
	const raw = "private-test-value"
	for _, value := range []any{
		domain.Secret(raw), domain.OTPChallenge{CodeHash: raw}, domain.Session{RefreshTokenHash: raw, CSRFToken: raw},
		domain.TokenPair{AccessToken: raw, RefreshToken: raw},
	} {
		var out bytes.Buffer
		slog.New(slog.NewJSONHandler(&out, nil)).Info("test", "value", value)
		if strings.Contains(out.String(), raw) || strings.Contains(fmt.Sprintf("%v %+v %#v", value, value, value), raw) {
			t.Fatalf("formatted %T exposed a secret", value)
		}
	}
}
