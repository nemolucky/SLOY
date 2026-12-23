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
	return err
}

type Config struct {
	Logger         LoggerConfig
	Server         HTTPServerConfig
	Postgres       PostgresConfig
	Redis          RedisConfig
	S3             S3Config
	StartupTimeout time.Duration `env:"STARTUP_TIMEOUT" envDefault:"6s"`
}

func Read() (*Config, error) {
	if err := Load(); err != nil {
		return nil, err
	}

	var c Config
	if err := env.Parse(&c); err != nil {
		return nil, err
	}
	if err := c.Server.validate(); err != nil {
		return nil, err
	}
	if err := c.Postgres.validate(); err != nil {
		return nil, err
	}
	if c.StartupTimeout <= 0 {
		return nil, fmt.Errorf("STARTUP_TIMEOUT must be positive")
	}

	return &c, nil
}
