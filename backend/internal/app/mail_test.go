package app

import (
	"io"
	"log/slog"
	"testing"

	"github.com/nemolucky/SLOY/backend/internal/config"
)

func TestMailProviderSelection(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		env      config.Environment
		provider string
		allowed  bool
	}{
		{config.EnvironmentDevelopment, "log", true},
		{config.EnvironmentTest, " LOG ", true},
		{config.EnvironmentStaging, "log", false},
		{config.EnvironmentProduction, "log", false},
		{config.EnvironmentProduction, "smtp", false},
		{config.EnvironmentDevelopment, "", false},
	} {
		t.Run(string(tc.env)+"/"+tc.provider, func(t *testing.T) {
			p, err := newMailProvider(&config.Config{Environment: tc.env, Mail: config.MailConfig{Provider: tc.provider}}, log)
			if (err == nil) != tc.allowed || (p != nil) != tc.allowed {
				t.Fatal("unexpected provider selection")
			}
		})
	}
}
