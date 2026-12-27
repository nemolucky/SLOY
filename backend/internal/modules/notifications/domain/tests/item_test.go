package domain_test

import (
	"errors"
	domain "github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"
	"strings"
	"testing"
)

func TestNewItem(t *testing.T) {
	for _, input := range []string{"  ", "x\x00", strings.Repeat("я", 121)} {
		if _, err := domain.NewItem(input); !errors.Is(err, domain.ErrName) {
			t.Errorf("accepted %q", input)
		}
	}
	if v, err := domain.NewItem(" Медовик  "); err != nil || v.Name != "Медовик" {
		t.Fatal(v, err)
	}
}
