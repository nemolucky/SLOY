package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/config"
	accountsrepo "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/worker"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	usersrepo "github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	usershttp "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/pkg/logger"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func Run(ctx context.Context) error {
	cfg, err := config.Read()
	if err != nil {
		return err
	}

	log, err := logger.New(logger.Config{
		Level:     cfg.Logger.Level,
		Format:    cfg.Logger.Format,
		AddSource: cfg.Logger.AddSource,
	})
	if err != nil {
		return err
	}
	slog.SetDefault(log)

	provider, err := newMailProvider(cfg, log)
	if err != nil {
		return err
	}

	deps, err := shared.New(ctx, *cfg)
	if err != nil {
		return err
	}
	defer func() {
		if err := deps.Close(); err != nil {
			log.Warn("close shared clients", "error", err)
		}
	}()

	images, imageRepo, err := newImages(*cfg, deps)
	if err != nil {
		return err
	}
	defer startImagesCleanup(ctx, *cfg, images, imageRepo, log)()

	accountService := accounts.New(accountsrepo.NewPostgres(deps.Postgres))
	profiles := users.New(usersrepo.NewPostgres(deps.Postgres), accountService, postgres.NewTxManager(deps.Postgres))
	auth, err := newAuth(cfg.Auth, cfg.Accounts, deps, provider, accountService, profiles)
	if err != nil {
		return err
	}

	anonymizer := accountService.NewAnonymizer(postgres.NewRootTxManager(deps.Postgres), profiles, auth.usecase, cfg.Accounts.DeletionGracePeriod)
	anonymization := worker.NewAnonymization(anonymizer, log, cfg.Accounts.AnonymizationInterval, cfg.Accounts.AnonymizationBatchSize)
	stopAnonymization := startAnonymization(ctx, cfg.Accounts.AnonymizationEnabled, anonymization.Run, log)
	defer stopAnonymization()

	router := newRouter(func(ctx context.Context) error { return deps.Ready(ctx, cfg.S3.Bucket) }, auth, newAccountsHandler(accountService, auth), usershttp.NewHandler(profiles), imageshttp.NewHandler(images, log), cfg.Server.TrustedProxies)
	server := newHTTPServer(cfg.Server, router)

	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Info("backend starting", "addr", server.Addr)

	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
