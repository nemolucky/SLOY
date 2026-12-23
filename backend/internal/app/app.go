package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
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

	// The Auth usecase will receive this provider when its routes are wired.
	if _, err := newMailProvider(cfg, log); err != nil {
		return err
	}

	// Auth routes will receive the manager when the usecases are wired.
	if _, err := token.NewManager(cfg.Auth.AccessSecret, cfg.Auth.RefreshSecret,
		cfg.Auth.JWTIssuer, cfg.Auth.JWTAudience, cfg.Auth.AccessTTL, cfg.Auth.RefreshTTL); err != nil {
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

	server := newDelivery(cfg.Server, deps.Postgres.Ping)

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
