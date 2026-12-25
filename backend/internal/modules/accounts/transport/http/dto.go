package httpapi

import (
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
)

// AccountResponse corresponds to the AccountResponse schema in OpenAPI.
type AccountResponse struct {
	ID        uuid.UUID     `json:"id"`
	Email     string        `json:"email"`
	Role      domain.Role   `json:"role"`
	Status    domain.Status `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type ChallengeResponse struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
	ExpiresIn   int64     `json:"expires_in"`
	ResendAfter int64     `json:"resend_after"`
}

type OTPVerificationRequest struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
	Code        string    `json:"code"`
}
