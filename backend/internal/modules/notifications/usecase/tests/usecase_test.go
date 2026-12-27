package usecase_test

import (
	"context"
	"errors"
	usecase "github.com/nemolucky/SLOY/backend/internal/modules/notifications/usecase"
	"testing"

	"github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"
)

type stub struct{ writes int }

func (s *stub) Create(_ context.Context, v domain.Item) (domain.Item, error) {
	s.writes++
	v.ID = 42
	return v, nil
}

func (s *stub) List(context.Context) ([]domain.Item, error) { return nil, nil }

func TestCreate(t *testing.T) {
	repo := &stub{}
	u := usecase.New(repo)
	if _, err := u.Create(t.Context(), " "); !errors.Is(err, usecase.ErrName) || repo.writes != 0 {
		t.Fatal("invalid input reached storage")
	}
	v, err := u.Create(t.Context(), "  Cake ")
	if err != nil || v.ID != 42 || v.Name != "Cake" || repo.writes != 1 {
		t.Fatal(v, err)
	}
}
