package config

import (
	"fmt"
	"strings"
)

type MailConfig struct {
	Provider string `env:"MAIL_PROVIDER" envDefault:"log"`
}

func (c MailConfig) validate(production bool) error {
	if strings.TrimSpace(c.Provider) == "" {
		return fmt.Errorf("MAIL_PROVIDER must not be empty")
	}
	if production && strings.EqualFold(strings.TrimSpace(c.Provider), "log") {
		return fmt.Errorf("MAIL_PROVIDER=log is not allowed in production")
	}
	return nil
}
