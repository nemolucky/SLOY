package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/config"
	accountsrepo "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	basketrepo "github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	baskethttp "github.com/nemolucky/SLOY/backend/internal/modules/basket/transport/http"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	catalogrepo "github.com/nemolucky/SLOY/backend/internal/modules/catalog/repository"
	cataloghttp "github.com/nemolucky/SLOY/backend/internal/modules/catalog/transport/http"
	catalog "github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	imagesrepo "github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	usersrepo "github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	usershttp "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

type application struct {
	basket     *basket.UseCase
	images     *images.UseCase
	imageRepo  *imagesrepo.Postgres
	profiles   *users.UseCase
	auth       *auth.UseCase
	anonymizer *accounts.Anonymizer
	router     func(imageshttp.UseCase) http.Handler
}

func assembleApplication(cfg config.Config, deps *shared.Shared, provider *mail.LogProvider, log *slog.Logger) (*application, error) {
	if deps == nil || deps.Postgres == nil || deps.Redis == nil || deps.Minio == nil {
		return nil, errors.New("application wiring requires PostgreSQL, Redis and S3 clients")
	}
	if provider == nil || log == nil {
		return nil, errors.New("application wiring requires a mail provider and logger")
	}

	images, imageRepo, err := newImages(cfg, deps)
	if err != nil {
		return nil, err
	}
	accountService := accounts.New(accountsrepo.NewPostgres(deps.Postgres))
	profiles := users.New(usersrepo.NewPostgres(deps.Postgres), accountService, postgres.NewTxManager(deps.Postgres))
	auth, err := newAuth(cfg.Auth, cfg.Accounts, deps, provider, accountService, profiles)
	if err != nil {
		return nil, err
	}
	anonymizer := accountService.NewAnonymizer(postgres.NewRootTxManager(deps.Postgres), profiles, auth.usecase, cfg.Accounts.DeletionGracePeriod)
	accountHandler := accountshttp.NewHandler(accountService, auth.usecase, auth.cookies)
	profileHandler := usershttp.NewHandler(profiles)
	catalogService := catalog.New(catalogrepo.NewPostgres(deps.Postgres), postgres.NewRootTxManager(deps.Postgres), images)
	basketRepo, err := basketrepo.NewRedis(deps.Redis, deps.BasketMutations, 300*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("wire Basket repository: %w", err)
	}
	basketService := basket.New(basketRepo, basketCatalog{lookup: catalogService.GetAvailableProducts})
	basketHandler := baskethttp.NewHandler(basketService, log)
	catalogHandler := cataloghttp.NewHandler(catalogService, images, cfg.Images.MaxSizeBytes, cfg.Images.MaxConcurrentProcessing, log)
	readiness := func(ctx context.Context) error { return deps.Ready(ctx, cfg.S3.Bucket) }
	return &application{
		basket:     basketService,
		images:     images,
		imageRepo:  imageRepo,
		profiles:   profiles,
		auth:       auth.usecase,
		anonymizer: anonymizer,
		router: func(source imageshttp.UseCase) http.Handler {
			return newRouter(readiness, auth, accountHandler, profileHandler, imageshttp.NewHandler(source, log), catalogHandler, basketHandler, cfg.Server.TrustedProxies)
		},
	}, nil
}
