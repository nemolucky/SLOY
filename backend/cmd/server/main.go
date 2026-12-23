package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/nemolucky/SLOY/backend/internal/app"
	"github.com/nemolucky/SLOY/backend/internal/docs"
)

func main() {
	spec := flag.Bool("openapi", false, "print OpenAPI JSON")
	flag.Parse()
	if *spec {
		if err := docs.WriteSpec(os.Stdout); err != nil {
			slog.Error("spec", "error", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx); err != nil {
		slog.Error("startup failed", "error", err)
		stop()
		os.Exit(1)
	}
}
