package config

import (
	"net/url"
	"testing"
)

func TestDSN(t *testing.T) {
	t.Setenv("POSTGRES_DSN", "")
	t.Setenv("POSTGRES_PASSWORD", "p@ss:/?#")
	u, err := url.Parse(DSN())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := u.User.Password(); p != "p@ss:/?#" {
		t.Fatal("password encoding")
	}
	t.Setenv("POSTGRES_DSN", "postgres://override/db")
	if DSN() != "postgres://override/db" {
		t.Fatal("override ignored")
	}
}
