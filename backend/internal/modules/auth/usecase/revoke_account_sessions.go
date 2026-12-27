package usecase

import (
	"context"

	"github.com/google/uuid"
)

func (r *UseCase) RevokeAccountSessions(ctx context.Context, id uuid.UUID, throughVersion int64) error {
	return r.verification.Sessions.RevokeAll(ctx, id, throughVersion)
}
