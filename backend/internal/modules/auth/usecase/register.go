package usecase

import (
	"context"
	"fmt"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func (r *UseCase) Register(ctx context.Context, input RegisterInput) (*RegisterOutput, error) {
	email, err := r.reserveOTP(ctx, input.Email, input.IP)
	if err != nil {
		return nil, err
	}
	occupied, err := r.deps.AccountLookup.EmailExists(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("register: check email occupancy: %w", err)
	}
	if occupied {
		return r.challengeResponse()
	}
	return r.issueOTP(ctx, email, domain.OTPPurposeRegister, nil, nil)
}
