package app

import (
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/nemolucky/SLOY/backend/internal/config"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	authmail "github.com/nemolucky/SLOY/backend/internal/modules/auth/mail"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/otp"
	authredis "github.com/nemolucky/SLOY/backend/internal/modules/auth/repository/redis"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpcookies"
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

func (a *authHTTP) register(r chi.Router) {
	r.Use(a.requireOrigin)
	r.Get("/csrf", a.handler.GetCSRFToken)
}

func newAuth(cfg config.AuthConfig, accountsCfg config.AccountsConfig, deps *shared.Shared, provider *mail.LogProvider, accountService *accounts.UseCase, profiles usecase.ProfileCreator) (*authHTTP, error) {
	cookies, err := httpcookies.New(cfg.CookieSecure, cfg.CookieSameSite)
	if err != nil {
		return nil, err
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
	authUseCase := usecase.New(accountService, limiter, authredis.NewRedisOTP(deps.Redis), authmail.NewOTPMailer(provider, cfg.OTPTTL),
		otp.Generate, hasher.Hash, usecase.RegisterConfig{
			OTPLength: cfg.OTPLength, OTPTTL: cfg.OTPTTL,
			Limits: usecase.OTPRateLimits{Cooldown: cfg.OTPResendInterval, EmailPerHour: cfg.OTPMaxSendsPerHour,
				IPMax: cfg.OTPIPMax, IPWindow: cfg.OTPIPWindow},
		}, usecase.Verification{
			Accounts: accountService, Deletion: accountService, Restoration: accountService, DeletionGracePeriod: accountsCfg.DeletionGracePeriod, Transactions: postgres.NewTxManager(deps.Postgres), Tokens: manager,
			Sessions: authredis.NewRedisSessions(deps.Redis), MaxAttempts: cfg.OTPMaxAttempts,
			Profiles: profiles,
		})
	return &authHTTP{
		cookies:       cookies,
		usecase:       authUseCase,
		authenticate:  authhttp.Authenticate(authUseCase, cookies),
		requireCSRF:   authhttp.RequireCSRF(authUseCase),
		requireOrigin: authhttp.RequireOrigin(cfg.AllowedOrigins),
		handler:       authhttp.NewHandler(authUseCase, cookies),
	}, nil
}
