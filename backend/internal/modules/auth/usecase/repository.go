package usecase

import (
	"context"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type Repository interface {
	Create(context.Context, domain.Item) (domain.Item, error)
	List(context.Context) ([]domain.Item, error)
}
