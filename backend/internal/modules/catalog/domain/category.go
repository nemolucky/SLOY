package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrInvalidTitle  = errors.New("invalid title")
	ErrInvalidParent = errors.New("invalid category parent")
)

type Category struct {
	ID        uuid.UUID
	ParentID  *uuid.UUID
	Title     string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Normalized returns a trimmed copy after checking local category invariants.
func (c Category) Normalized() (Category, error) {
	title, err := normalizeTitle(c.Title, 100)
	if err != nil {
		return Category{}, err
	}
	if c.ParentID != nil && (*c.ParentID == uuid.Nil || *c.ParentID == c.ID) {
		return Category{}, ErrInvalidParent
	}
	c.Title = title
	return c, nil
}

func normalizeTitle(raw string, maxRunes int) (string, error) {
	title := strings.TrimSpace(raw)
	if !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 ||
		title == "" || utf8.RuneCountInString(title) > maxRunes {
		return "", ErrInvalidTitle
	}
	return title, nil
}
