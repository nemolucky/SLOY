package usecase

import (
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type RegisterConfig struct {
	OTPLength int
	OTPTTL    time.Duration
	Limits    OTPRateLimits
}

type UseCase struct {
	accounts   AccountEmailLookup
	limiter    OTPRateLimiter
	challenges OTPRepository
	mailer     RegistrationMailer
	generate   func(int) (string, error)
	hash       func(uuid.UUID, string) domain.Secret
	config     RegisterConfig
}

func New(accounts AccountEmailLookup, limiter OTPRateLimiter, challenges OTPRepository,
	mailer RegistrationMailer, generate func(int) (string, error), hash func(uuid.UUID, string) domain.Secret,
	config RegisterConfig) *UseCase {
	return &UseCase{accounts: accounts, limiter: limiter, challenges: challenges, mailer: mailer,
		generate: generate, hash: hash, config: config}
}
