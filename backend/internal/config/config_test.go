package config

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
)

func TestDSN(t *testing.T) {
	t.Setenv("POSTGRES_DSN", "")
	t.Setenv("POSTGRES_PASSWORD", "p@ss:/?#")
	c, err := ReadPostgres()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.ConnectionString())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := u.User.Password(); p != "p@ss:/?#" {
		t.Fatal("password encoding")
	}
	t.Setenv("POSTGRES_DSN", "postgres://override/db")
	c, err = ReadPostgres()
	if err != nil {
		t.Fatal(err)
	}
	if c.ConnectionString() != "postgres://override/db" {
		t.Fatal("override ignored")
	}
}

func TestServerConfig(t *testing.T) {
	for _, key := range []string{"HTTP_ADDR", "HTTP_READ_HEADER_TIMEOUT", "HTTP_READ_TIMEOUT", "HTTP_WRITE_TIMEOUT", "HTTP_IDLE_TIMEOUT", "HTTP_SHUTDOWN_TIMEOUT"} {
		t.Setenv(key, "")
	}
	var c Config
	err := parseEnv(&c)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Server.validate(); err != nil {
		t.Fatal(err)
	}
	if c.Server.Addr != "127.0.0.1:8080" || c.Server.ReadHeaderTimeout != 5*time.Second || c.Server.ShutdownTimeout != 10*time.Second {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	t.Setenv("HTTP_READ_TIMEOUT", "25s")
	err = parseEnv(&c)
	if err != nil || c.Server.ReadTimeout != 25*time.Second {
		t.Fatalf("override: %v, %v", c.Server.ReadTimeout, err)
	}
	if err := c.Server.validate(); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"invalid", "-1s", "0s"} {
		t.Setenv("HTTP_READ_TIMEOUT", value)
		var c Config
		err := parseEnv(&c)
		if err == nil {
			err = c.validate()
		}
		if err == nil || (!strings.Contains(err.Error(), "HTTP_READ_TIMEOUT") && !strings.Contains(err.Error(), "ReadTimeout")) {
			t.Fatalf("expected named error for %q, got %v", value, err)
		}
	}
}

func TestPostgresPool(t *testing.T) {
	for _, key := range []string{"POSTGRES_MAX_CONNS", "POSTGRES_MIN_IDLE_CONNS", "POSTGRES_CONN_MAX_LIFETIME", "POSTGRES_CONN_MAX_IDLE_TIME"} {
		t.Setenv(key, "")
	}
	c, err := ReadPostgres()
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxConns != 20 || c.MinIdleConns != 2 || c.ConnMaxLifetime != 30*time.Minute || c.ConnMaxIdleTime != 5*time.Minute {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	for _, tc := range []struct{ key, value string }{
		{"POSTGRES_MAX_CONNS", "0"},
		{"POSTGRES_MAX_CONNS", "abc"},
		{"POSTGRES_MAX_CONNS", "2147483648"},
		{"POSTGRES_MIN_IDLE_CONNS", "-1"},
		{"POSTGRES_MIN_IDLE_CONNS", "21"},
		{"POSTGRES_CONN_MAX_LIFETIME", "-1s"},
		{"POSTGRES_CONN_MAX_LIFETIME", "0s"},
		{"POSTGRES_CONN_MAX_IDLE_TIME", "0s"},
		{"POSTGRES_CONN_MAX_IDLE_TIME", "invalid"},
	} {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			fieldNames := map[string]string{"POSTGRES_MAX_CONNS": "MaxConns", "POSTGRES_MIN_IDLE_CONNS": "MinIdleConns", "POSTGRES_CONN_MAX_LIFETIME": "ConnMaxLifetime", "POSTGRES_CONN_MAX_IDLE_TIME": "ConnMaxIdleTime"}
			if _, err := ReadPostgres(); err == nil || (!strings.Contains(err.Error(), tc.key) && !strings.Contains(err.Error(), fieldNames[tc.key])) {
				t.Fatalf("expected named error, got %v", err)
			}
		})
	}
	t.Setenv("POSTGRES_MIN_IDLE_CONNS", "0")
	if _, err := ReadPostgres(); err != nil {
		t.Fatal(err)
	}
}

func TestNestedConfigTags(t *testing.T) {
	c, err := env.ParseAsWithOptions[Config](env.Options{Environment: map[string]string{
		"HTTP_ADDR": ":9090", "HTTP_READ_TIMEOUT": "25s",
		"POSTGRES_HOST": "postgres", "POSTGRES_MAX_CONNS": "40",
		"REDIS_ADDR": "redis:6379", "REDIS_PASSWORD": "redis-secret",
		"S3_ENDPOINT": "storage:9000", "S3_TLS": "true",
		"S3_ACCESS_KEY": "access", "S3_SECRET_KEY": "secret",
		"STARTUP_TIMEOUT": "12s",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Addr != ":9090" || c.Server.ReadTimeout != 25*time.Second || c.Postgres.Host != "postgres" || c.Postgres.MaxConns != 40 || c.Redis.Addr != "redis:6379" || c.Redis.Password != "redis-secret" || c.S3.Endpoint != "storage:9000" || !c.S3.TLS || c.S3.AccessKey != "access" || c.S3.SecretKey != "secret" || c.StartupTimeout != 12*time.Second {
		t.Fatal("nested config tags were not applied")
	}
	if _, err := env.ParseAsWithOptions[Config](env.Options{Environment: map[string]string{"S3_TLS": "invalid"}}); err == nil {
		t.Fatal("expected invalid boolean error")
	}
}
