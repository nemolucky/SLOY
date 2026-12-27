package app

import (
	"context"
	"log/slog"
	"testing"
)

func TestAnonymizationLifecycle(t *testing.T) {
	run := make(chan struct{})
	stop := startAnonymization(t.Context(), false, func(context.Context) error {
		close(run)
		return nil
	}, slog.Default())
	stop()
	select {
	case <-run:
		t.Fatal("disabled worker was started")
	default:
	}

	exited := make(chan struct{})
	stop = startAnonymization(t.Context(), true, func(ctx context.Context) error {
		<-ctx.Done()
		close(exited)
		return nil
	}, slog.Default())
	stop()
	select {
	case <-exited:
	default:
		t.Fatal("shutdown returned before the worker exited")
	}
}
