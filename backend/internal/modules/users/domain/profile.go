package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Profile struct {
	ID         uuid.UUID
	FirstName  *string
	LastName   *string
	MiddleName *string
	Phone      *string
	Telegram   *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

var (
	ErrInvalidProfile  = errors.New("invalid profile")
	ErrProfileNotFound = errors.New("profile not found")
)

var (
	phonePattern    = regexp.MustCompile("^[+][1-9][0-9]{1,14}$")
	telegramPattern = regexp.MustCompile("^[A-Za-z0-9_]{5,32}$")
)

// Normalized validates personal fields and returns a trimmed copy of the profile.
func (p Profile) Normalized() (Profile, error) {
	for _, field := range []**string{&p.FirstName, &p.LastName, &p.MiddleName, &p.Phone, &p.Telegram} {
		if *field == nil {
			continue
		}
		raw := **field
		if !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
			return Profile{}, ErrInvalidProfile
		}
		value := strings.TrimSpace(raw)
		if value == "" {
			return Profile{}, ErrInvalidProfile
		}
		*field = &value
	}
	for _, name := range []*string{p.FirstName, p.LastName, p.MiddleName} {
		if name != nil && utf8.RuneCountInString(*name) > 100 {
			return Profile{}, ErrInvalidProfile
		}
	}
	if p.Phone != nil && !phonePattern.MatchString(*p.Phone) {
		return Profile{}, ErrInvalidProfile
	}
	if p.Telegram != nil && !telegramPattern.MatchString(*p.Telegram) {
		return Profile{}, ErrInvalidProfile
	}
	return p, nil
}
