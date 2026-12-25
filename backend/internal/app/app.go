package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/config"
	accountsrepo "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	"github.com/nemolucky/SLOY/backend/pkg/logger"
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

	accountService := accounts.New(accountsrepo.NewPostgres(deps.Postgres))
	auth, err := newAuth(cfg.Auth, cfg.Accounts, deps, provider, accountService)
	if err != nil {
		return err
	}

	server := newDelivery(cfg.Server, deps.Postgres.Ping,
		moduleRoutes{path: "/api/v1/auth", register: auth.register},
		accountsRoutes(accountService, auth),
	)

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
