package domain_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
)

func str(s string) *string { return &s }

func TestProfileNormalized(t *testing.T) {
	now := time.Now()
	profile := domain.Profile{
		ID: uuid.New(), CreatedAt: now, UpdatedAt: now.Add(time.Hour),
		FirstName: str("  АнНа  Мария\u00a0"), LastName: str(" O’Neil "),
		MiddleName: str(" 李 "), Phone: str(" +79991234567 "), Telegram: str(" Ab_09 "),
	}
	want := domain.Profile{
		ID: profile.ID, CreatedAt: profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
		FirstName: str("АнНа  Мария"), LastName: str("O’Neil"),
		MiddleName: str("李"), Phone: str("+79991234567"), Telegram: str("Ab_09"),
	}
	got, err := profile.Normalized()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized profile mismatch: %+v, %v", got, err)
	}
	if *profile.FirstName != "  АнНа  Мария\u00a0" {
		t.Fatal("modified source profile")
	}
}

func TestProfileValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile domain.Profile
		wantErr error
	}{
		{"empty profile", domain.Profile{}, nil},
		{"one rune", domain.Profile{FirstName: str("李")}, nil},
		{"100 runes", domain.Profile{LastName: str(strings.Repeat("Я", 100))}, nil},
		{"101 runes", domain.Profile{MiddleName: str(strings.Repeat("Я", 101))}, domain.ErrInvalidProfile},
		{"empty name", domain.Profile{FirstName: str("")}, domain.ErrInvalidProfile},
		{"only whitespace", domain.Profile{LastName: str(" \u2003 ")}, domain.ErrInvalidProfile},
		{"invalid UTF-8", domain.Profile{MiddleName: str("A\xff")}, domain.ErrInvalidProfile},
		{"embedded control", domain.Profile{FirstName: str("A\x00B")}, domain.ErrInvalidProfile},
		{"leading tab", domain.Profile{LastName: str("\tSmith")}, domain.ErrInvalidProfile},
		{"trailing control", domain.Profile{Phone: str("+79991234567\n")}, domain.ErrInvalidProfile},
		{"15 digits", domain.Profile{Phone: str("+123456789012345")}, nil},
		{"16 digits", domain.Profile{Phone: str("+1234567890123456")}, domain.ErrInvalidProfile},
		{"country code only", domain.Profile{Phone: str("+7")}, domain.ErrInvalidProfile},
		{"missing plus", domain.Profile{Phone: str("79991234567")}, domain.ErrInvalidProfile},
		{"leading zero", domain.Profile{Phone: str("+01234567")}, domain.ErrInvalidProfile},
		{"formatted phone", domain.Profile{Phone: str("+7 999-123")}, domain.ErrInvalidProfile},
		{"telegram 4", domain.Profile{Telegram: str("abcd")}, domain.ErrInvalidProfile},
		{"telegram 5", domain.Profile{Telegram: str("Ab_12")}, nil},
		{"telegram 32", domain.Profile{Telegram: str(strings.Repeat("a", 32))}, nil},
		{"telegram 33", domain.Profile{Telegram: str(strings.Repeat("a", 33))}, domain.ErrInvalidProfile},
		{"telegram prefix", domain.Profile{Telegram: str("@alice")}, domain.ErrInvalidProfile},
		{"telegram non ASCII", domain.Profile{Telegram: str("Алиса")}, domain.ErrInvalidProfile},
		{"telegram punctuation", domain.Profile{Telegram: str("alice.b")}, domain.ErrInvalidProfile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.profile.Normalized()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got, tc.profile) {
				t.Fatal("unexpected change to normalized or nullable fields")
			}
		})
	}
}
