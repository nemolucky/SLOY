package app

import (
	"context"
	"log/slog"
)

func startAnonymization(ctx context.Context, enabled bool, run func(context.Context) error, log *slog.Logger) func() {
	if !enabled {
		return func() {}
	}

	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := run(workerCtx); err != nil {
			log.ErrorContext(workerCtx, "account anonymization worker stopped with an error")
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
