package config

import (
	"fmt"
	"time"
)

type HTTPServerConfig struct {
	TrustedProxies    TrustedProxies `env:"HTTP_TRUSTED_PROXIES"`
	MaxHeaderBytes    int            `env:"HTTP_MAX_HEADER_BYTES" envDefault:"16384"`
	Addr              string         `env:"HTTP_ADDR" envDefault:"127.0.0.1:8080"`
	ReadHeaderTimeout time.Duration  `env:"HTTP_READ_HEADER_TIMEOUT" envDefault:"5s"`
	ReadTimeout       time.Duration  `env:"HTTP_READ_TIMEOUT" envDefault:"10s"`
	WriteTimeout      time.Duration  `env:"HTTP_WRITE_TIMEOUT" envDefault:"10s"`
	IdleTimeout       time.Duration  `env:"HTTP_IDLE_TIMEOUT" envDefault:"60s"`
	ShutdownTimeout   time.Duration  `env:"HTTP_SHUTDOWN_TIMEOUT" envDefault:"10s"`
}

func readServer() (HTTPServerConfig, error) {
	var c HTTPServerConfig
	if err := parseEnv(&c); err != nil {
		return c, err
	}
	return c, c.validate()
}

func (c HTTPServerConfig) validate() error {
	if c.MaxHeaderBytes <= 0 {
		return fmt.Errorf("HTTP_MAX_HEADER_BYTES must be positive")
	}
	for _, field := range []struct {
		key   string
		value time.Duration
	}{
		{"HTTP_READ_HEADER_TIMEOUT", c.ReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", c.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", c.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", c.IdleTimeout},
		{"HTTP_SHUTDOWN_TIMEOUT", c.ShutdownTimeout},
	} {
		if field.value <= 0 {
			return fmt.Errorf("%s must be positive", field.key)
		}
	}
	return nil
}
