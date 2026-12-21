package usecase

import (
	"context"

	"github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"
)

var ErrName = domain.ErrName

type UseCase struct{ repo Repository }

func New(repo Repository) UseCase { return UseCase{repo: repo} }

func (u UseCase) Create(ctx context.Context, raw string) (domain.Item, error) {
	item, err := domain.NewItem(raw)
	if err != nil {
		return domain.Item{}, err
	}
	return u.repo.Create(ctx, item)
}

func (u UseCase) List(ctx context.Context) ([]domain.Item, error) { return u.repo.List(ctx) }
