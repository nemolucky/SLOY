package httpapi_test

import (
	"context"

	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type authStub struct {
	requestDelete func(context.Context, auth.RequestDeleteInput) (*auth.RegisterOutput, error)
	confirmDelete func(context.Context, auth.ConfirmDeleteInput) error
	restore       func(context.Context, auth.RequestRestoreInput) (*auth.RegisterOutput, error)
}

func (s authStub) RequestDelete(ctx context.Context, input auth.RequestDeleteInput) (*auth.RegisterOutput, error) {
	return s.requestDelete(ctx, input)
}
func (s authStub) ConfirmDelete(ctx context.Context, input auth.ConfirmDeleteInput) error {
	return s.confirmDelete(ctx, input)
}
func (s authStub) RequestRestore(ctx context.Context, input auth.RequestRestoreInput) (*auth.RegisterOutput, error) {
	return s.restore(ctx, input)
}
