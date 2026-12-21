package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNewItem(t *testing.T) {
	for _, input := range []string{"  ", "x\x00", strings.Repeat("я", 121)} {
		if _, err := NewItem(input); !errors.Is(err, ErrName) {
			t.Errorf("accepted %q", input)
		}
	}
	if v, err := NewItem(" Медовик  "); err != nil || v.Name != "Медовик" {
		t.Fatal(v, err)
	}
}
