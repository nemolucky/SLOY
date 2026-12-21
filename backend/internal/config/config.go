package config

import (
	"database/sql"

	_ "github.com/jackc/pgx/v5/stdlib"

	"errors"
	"github.com/joho/godotenv"
	"net"
	"net/url"
	"os"
)

func Load() error {
	err := godotenv.Load()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func DSN() string {
	if v := os.Getenv("POSTGRES_DSN"); v != "" {
		return v
	}
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(Env("POSTGRES_HOST", "localhost"), Env("POSTGRES_PORT", "5432")), User: url.UserPassword(os.Getenv("POSTGRES_USER"), os.Getenv("POSTGRES_PASSWORD")), Path: "/" + os.Getenv("POSTGRES_DB")}
	q := u.Query()
	q.Set("sslmode", Env("POSTGRES_SSL_MODE", "disable"))
	u.RawQuery = q.Encode()
	return u.String()
}
func Open() (*sql.DB, error) { return sql.Open("pgx", DSN()) }
