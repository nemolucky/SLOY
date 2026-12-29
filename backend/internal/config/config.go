package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

func Load() error {
	err := godotenv.Load()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("could not load .env")
	}
	return nil
}

type Config struct {
	Environment    Environment `env:"APP_ENV" envDefault:"development"`
	Auth           AuthConfig
	Accounts       AccountsConfig
	Mail           MailConfig
	Logger         LoggerConfig
	Server         HTTPServerConfig
	Postgres       PostgresConfig
	Redis          RedisConfig
	S3             S3Config
	Images         ImagesConfig
	ImagesCleanup  ImagesCleanupConfig
	StartupTimeout time.Duration `env:"STARTUP_TIMEOUT" envDefault:"6s"`
}

func Read() (*Config, error) {
	if err := Load(); err != nil {
		return nil, err
	}

	var c Config
	if err := parseEnv(&c); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c Config) validate() error {
	if err := c.Environment.validate(); err != nil {
		return err
	}
	if err := c.Server.validate(); err != nil {
		return err
	}
	if err := c.Postgres.validate(); err != nil {
		return err
	}
	if c.StartupTimeout <= 0 {
		return fmt.Errorf("STARTUP_TIMEOUT must be positive")
	}

	production := c.Environment == EnvironmentProduction
	if err := c.Auth.validate(production); err != nil {
		return err
	}
	if err := c.Accounts.validate(); err != nil {
		return err
	}
	if err := c.S3.validate(production); err != nil {
		return err
	}
	if err := c.Mail.validate(c.Environment); err != nil {
		return err
	}
	if err := c.Images.Validate(); err != nil {
		return err
	}
	return c.ImagesCleanup.validate()
}

func parseEnv(dst any) error {
	err := env.Parse(dst)
	if err == nil {
		return nil
	}
	var parseErr env.ParseError
	if errors.As(err, &parseErr) {
		return fmt.Errorf("invalid environment configuration for field %s", parseErr.Name)
	}
	return errors.New("invalid environment configuration")
}
