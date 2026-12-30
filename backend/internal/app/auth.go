package app

import (
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/config"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	authmail "github.com/nemolucky/SLOY/backend/internal/modules/auth/mail"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/otp"
	authredis "github.com/nemolucky/SLOY/backend/internal/modules/auth/repository/redis"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

type authHTTP struct {
	cookies       *httpcookies.Manager
	usecase       *usecase.UseCase
	authenticate  func(http.Handler) http.Handler
	requireCSRF   func(http.Handler) http.Handler
	requireOrigin func(http.Handler) http.Handler
	handler       *authhttp.Handler
}

func newAuth(cfg config.AuthConfig, accountsCfg config.AccountsConfig, deps *shared.Shared, provider *mail.LogProvider, accountService *accounts.UseCase, profiles usecase.ProfileCreator) (*authHTTP, error) {
	settings := usecase.Config{
		OTPLength:           cfg.OTPLength,
		OTPTTL:              cfg.OTPTTL,
		OTPMaxAttempts:      cfg.OTPMaxAttempts,
		DeletionGracePeriod: accountsCfg.DeletionGracePeriod,
		OTPLimits: usecase.OTPRateLimits{
			Cooldown: cfg.OTPResendInterval, EmailPerHour: cfg.OTPMaxSendsPerHour,
			IPMax: cfg.OTPIPMax, IPWindow: cfg.OTPIPWindow,
			GlobalMax: cfg.OTPGlobalMax, GlobalWindow: cfg.OTPGlobalWindow,
		},
	}

	hasher, err := otp.NewHasher(cfg.OTPSecret)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.Strict().DecodeString(cfg.OTPSecret)
	if err != nil {
		return nil, fmt.Errorf("auth: invalid AUTH_OTP_SECRET")
	}
	limiter, err := authredis.NewRedisOTPRateLimiter(deps.Redis, key)
	if err != nil {
		return nil, err
	}
	manager, err := token.NewManager(cfg.AccessSecret, cfg.RefreshSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.AccessTTL, cfg.RefreshTTL)
	if err != nil {
		return nil, err
	}
	otpRepository, err := authredis.NewRedisOTP(deps.Redis, key, usecase.VerificationRateLimits{
		GlobalMax: cfg.VerifyGlobalMax, GlobalWindow: cfg.VerifyGlobalWindow,
		IPMax: cfg.VerifyIPMax, IPWindow: cfg.VerifyIPWindow,
		EmailMax: cfg.VerifyEmailMax, EmailWindow: cfg.VerifyEmailWindow,
	})
	if err != nil {
		return nil, err
	}
	adapters := usecase.Dependencies{
		AccountLookup: accountService,
		AccountStore:  accountService,
		Deletion:      accountService,
		Restoration:   accountService,
		Profiles:      profiles,
		Transactions:  postgres.NewTxManager(deps.Postgres),
		Challenges:    otpRepository,
		Limiter:       limiter,
		Mailer:        authmail.NewOTPMailer(provider, cfg.OTPTTL),
		GenerateOTP:   otp.Generate,
		HashOTP:       hasher.Hash,
		Tokens:        manager,
		Sessions:      authredis.NewRedisSessions(deps.Redis, cfg.SessionMaxPerAccount, cfg.SessionRevokeBatchSize),
	}
	authUseCase, err := usecase.New(adapters, settings)
	if err != nil {
		return nil, err
	}
	cookies, err := httpcookies.New(cfg.CookieSecure, cfg.CookieSameSite)
	if err != nil {
		return nil, err
	}
	handler := authhttp.NewHandler(authUseCase, cookies)
	return &authHTTP{
		cookies:       cookies,
		usecase:       authUseCase,
		authenticate:  middleware.Authenticate(authUseCase, cookies),
		requireCSRF:   middleware.RequireCSRF(authUseCase),
		requireOrigin: middleware.RequireOrigin(cfg.AllowedOrigins),
		handler:       handler,
	}, nil
}
