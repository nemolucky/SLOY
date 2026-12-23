package config

import (
	"fmt"
	"strings"
)

type MailConfig struct {
	Provider string `env:"MAIL_PROVIDER" envDefault:"log"`
}

func (c MailConfig) validate(environment Environment) error {
	if strings.TrimSpace(c.Provider) == "" {
		return fmt.Errorf("MAIL_PROVIDER must not be empty")
	}
	if strings.EqualFold(strings.TrimSpace(c.Provider), "log") &&
		environment != EnvironmentDevelopment && environment != EnvironmentTest {
		return fmt.Errorf("MAIL_PROVIDER=log is allowed only in development and test")
	}
	return nil
}
