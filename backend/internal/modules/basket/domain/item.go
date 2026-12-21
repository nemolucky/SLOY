package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrName = errors.New("name must contain 1 to 120 characters")

type Item struct {
	ID   int64
	Name string
}

func NewItem(raw string) (Item, error) {
	name := strings.TrimSpace(raw)
	if name == "" || strings.ContainsRune(name, 0) || utf8.RuneCountInString(name) > 120 {
		return Item{}, ErrName
	}
	return Item{Name: name}, nil
}
