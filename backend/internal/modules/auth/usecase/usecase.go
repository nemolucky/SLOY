package usecase

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type Config struct {
	OTPLength           int
	OTPTTL              time.Duration
	OTPMaxAttempts      int
	OTPLimits           OTPRateLimits
	DeletionGracePeriod time.Duration
}

type Dependencies struct {
	AccountLookup Accounts
	AccountStore  AccountStore
	Deletion      AccountSoftDeleter
	Restoration   AccountRestorer
	Profiles      ProfileCreator
	Transactions  TransactionManager

	Challenges  OTPRepository
	Limiter     OTPRateLimiter
	Mailer      OTPMailer
	GenerateOTP func(int) (string, error)
	HashOTP     func(uuid.UUID, string) domain.Secret
	Tokens      TokenManager
	Sessions    SessionsRepository
}

type UseCase struct {
	deps   Dependencies
	config Config
}

func New(deps Dependencies, config Config) (*UseCase, error) {
	var invalid string
	switch {
	case deps.AccountLookup == nil:
		invalid = "AccountLookup is required"
	case deps.AccountStore == nil:
		invalid = "AccountStore is required"
	case deps.Deletion == nil:
		invalid = "Deletion is required"
	case deps.Restoration == nil:
		invalid = "Restoration is required"
	case deps.Profiles == nil:
		invalid = "Profiles is required"
	case deps.Transactions == nil:
		invalid = "Transactions is required"
	case deps.Challenges == nil:
		invalid = "Challenges is required"
	case deps.Limiter == nil:
		invalid = "Limiter is required"
	case deps.Mailer == nil:
		invalid = "Mailer is required"
	case deps.GenerateOTP == nil:
		invalid = "GenerateOTP is required"
	case deps.HashOTP == nil:
		invalid = "HashOTP is required"
	case deps.Tokens == nil:
		invalid = "Tokens is required"
	case deps.Sessions == nil:
		invalid = "Sessions is required"
	case config.OTPLength != domain.OTPLength:
		invalid = "OTPLength is invalid"
	case config.OTPTTL <= 0:
		invalid = "OTPTTL must be positive"
	case config.OTPMaxAttempts <= 0:
		invalid = "OTPMaxAttempts must be positive"
	case config.DeletionGracePeriod <= 0:
		invalid = "DeletionGracePeriod must be positive"
	}
	if invalid != "" {
		return nil, fmt.Errorf("%w: %s", ErrVerificationUnavailable, invalid)
	}
	return &UseCase{deps: deps, config: config}, nil
}
