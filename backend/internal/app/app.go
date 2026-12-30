package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/worker"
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

	app, err := assembleApplication(*cfg, deps, provider, log)
	if err != nil {
		return err
	}
	stopImagesCleanup := startImagesCleanup(ctx, *cfg, app.images, app.imageRepo, log)
	defer stopImagesCleanup()

	anonymization := worker.NewAnonymization(app.anonymizer, log, cfg.Accounts.AnonymizationInterval, cfg.Accounts.AnonymizationBatchSize)
	stopAnonymization := startAnonymization(ctx, cfg.Accounts.AnonymizationEnabled, anonymization.Run, log)
	defer stopAnonymization()

	server := newHTTPServer(cfg.Server, app.router(app.images))
	return serveHTTP(ctx, server, cfg.Server.ShutdownTimeout, log)
}

func serveHTTP(ctx context.Context, server *http.Server, shutdownTimeout time.Duration, log *slog.Logger) error {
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
