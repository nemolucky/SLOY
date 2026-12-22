package config

import (
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/caarlos0/env/v11"
)

type PostgresConfig struct {
	DSN             string        `env:"POSTGRES_DSN"`
	Host            string        `env:"POSTGRES_HOST" envDefault:"localhost"`
	Port            string        `env:"POSTGRES_PORT" envDefault:"5432"`
	User            string        `env:"POSTGRES_USER"`
	Password        string        `env:"POSTGRES_PASSWORD"`
	Database        string        `env:"POSTGRES_DB"`
	SSLMode         string        `env:"POSTGRES_SSL_MODE" envDefault:"disable"`
	MaxConns        int32         `env:"POSTGRES_MAX_CONNS" envDefault:"20"`
	MinIdleConns    int32         `env:"POSTGRES_MIN_IDLE_CONNS" envDefault:"2"`
	ConnMaxLifetime time.Duration `env:"POSTGRES_CONN_MAX_LIFETIME" envDefault:"30m"`
	ConnMaxIdleTime time.Duration `env:"POSTGRES_CONN_MAX_IDLE_TIME" envDefault:"5m"`
}

func ReadPostgres() (PostgresConfig, error) {
	var c PostgresConfig
	if err := env.Parse(&c); err != nil {
		return c, err
	}
	return c, c.validate()
}

func (c PostgresConfig) validate() error {
	if c.MaxConns <= 0 {
		return fmt.Errorf("POSTGRES_MAX_CONNS must be positive")
	}
	if c.MinIdleConns < 0 || c.MinIdleConns > c.MaxConns {
		return fmt.Errorf("POSTGRES_MIN_IDLE_CONNS must be between zero and POSTGRES_MAX_CONNS")
	}
	if c.ConnMaxLifetime < 0 {
		return fmt.Errorf("POSTGRES_CONN_MAX_LIFETIME must be non-negative")
	}
	if c.ConnMaxIdleTime < 0 {
		return fmt.Errorf("POSTGRES_CONN_MAX_IDLE_TIME must be non-negative")
	}
	return nil
}

func (c PostgresConfig) ConnectionString() string {
	if c.DSN != "" {
		return c.DSN
	}
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, c.Port), User: url.UserPassword(c.User, c.Password), Path: "/" + c.Database}
	q := u.Query()
	q.Set("sslmode", c.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
