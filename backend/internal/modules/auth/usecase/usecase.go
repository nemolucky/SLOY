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

type Verification struct {
	Restoration         AccountRestorer
	DeletionGracePeriod time.Duration
	Deletion            AccountSoftDeleter
	Accounts            VerificationAccounts
	Profiles            ProfileCreator
	Transactions        TransactionManager
	Tokens              TokenManager
	Sessions            SessionsRepository
	MaxAttempts         int
}

type UseCase struct {
	verification Verification
	accounts     Accounts
	limiter      OTPRateLimiter
	challenges   OTPRepository
	mailer       OTPMailer
	generate     func(int) (string, error)
	hash         func(uuid.UUID, string) domain.Secret
	config       RegisterConfig
}

func New(accounts Accounts, limiter OTPRateLimiter, challenges OTPRepository,
	mailer OTPMailer, generate func(int) (string, error), hash func(uuid.UUID, string) domain.Secret,
	config RegisterConfig, verification Verification) *UseCase {
	return &UseCase{verification: verification, accounts: accounts, limiter: limiter, challenges: challenges, mailer: mailer,
		generate: generate, hash: hash, config: config}
}
