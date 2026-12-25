package httpdto

import (
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	authdomain "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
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

type EmailRequest struct {
	Email string `json:"email"`
}

type VerifyResponse struct {
	Account   AccountResponse `json:"account"`
	CSRFToken string          `json:"csrf_token"`
}

type CSRFResponse struct {
	CSRFToken string `json:"csrf_token"`
}

func Account(account *domain.Account) AccountResponse {
	return AccountResponse{
		ID: account.ID, Email: *account.Email, Role: account.Role, Status: account.Status,
		CreatedAt: account.CreatedAt.UTC(), UpdatedAt: account.UpdatedAt.UTC(),
	}
}

func (r OTPVerificationRequest) Valid() bool {
	if r.ChallengeID == uuid.Nil || len(r.Code) != authdomain.OTPLength {
		return false
	}
	for i := range len(r.Code) {
		if r.Code[i] < '0' || r.Code[i] > '9' {
			return false
		}
	}
	return true
}
