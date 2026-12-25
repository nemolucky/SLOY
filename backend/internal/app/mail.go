package app

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
)

func newMailProvider(cfg *config.Config, log *slog.Logger) (*mail.LogProvider, error) {
	if strings.EqualFold(strings.TrimSpace(cfg.Mail.Provider), "log") &&
		(cfg.Environment == config.EnvironmentDevelopment || cfg.Environment == config.EnvironmentTest) {
		return mail.NewLogProvider(log), nil
	}
	return nil, fmt.Errorf("app: MAIL_PROVIDER is unsupported in this environment")
}
