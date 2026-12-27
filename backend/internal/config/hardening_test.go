package config

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

func TestTrustedProxiesConfiguration(t *testing.T) {
	c, err := parseAuthTestConfig(map[string]string{"HTTP_TRUSTED_PROXIES": "192.0.2.3, 2001:db8:1::22/48, ::ffff:198.51.100.8/120"})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"192.0.2.3/32", "2001:db8:1::/48", "198.51.100.0/24"} {
		if len(c.Server.TrustedProxies) != 3 || c.Server.TrustedProxies[i].String() != want {
			t.Fatal("incorrect trusted proxy configuration")
		}
	}
	for _, value := range []string{"192.0.2.1/99", "invalid", "0.0.0.0/0", "::/0", "::ffff:0.0.0.0/96", "192.0.2.1,", "fe80::1%eth0"} {
		t.Run(value, func(t *testing.T) {
			if _, err := parseAuthTestConfig(map[string]string{"HTTP_TRUSTED_PROXIES": value}); err == nil {
				t.Fatal("accepted invalid proxy list")
			}
		})
	}
	c, err = parseAuthTestConfig(map[string]string{"HTTP_MAX_HEADER_BYTES": "0"})
	if err != nil || c.Server.validate() == nil {
		t.Fatal("expected invalid header limit")
	}
}

func TestProductionOriginsAndPlaceholder(t *testing.T) {
	for _, tc := range []struct{ origin, secret, want string }{
		{"", fixtureSecret(1), "AUTH_ALLOWED_ORIGINS"},
		{"http://localhost:3000", fixtureSecret(1), "AUTH_ALLOWED_ORIGINS"},
		{"https://*.example.test", fixtureSecret(1), "AUTH_ALLOWED_ORIGINS"},
		{"https://app.example.test", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("change-me", 4))), "AUTH_ACCESS_SECRET"},
		{"https://app.example.test", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("abcdef", 6))), "AUTH_ACCESS_SECRET"},
		{"https://app.example.test", fixtureSecret(1), ""},
	} {
		c, err := parseAuthTestConfig(map[string]string{"APP_ENV": "production", "AUTH_ALLOWED_ORIGINS": tc.origin, "AUTH_ACCESS_SECRET": tc.secret, "AUTH_COOKIE_SECURE": "true", "MAIL_PROVIDER": "smtp"})
		if err != nil {
			t.Fatal(err)
		}
		err = c.validate()
		if tc.want == "" {
			if err != nil {
				t.Fatal(err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.secret) {
			t.Fatalf("expected sanitized validation error for %s", tc.want)
		}
	}
}

func TestReadRedactsConfigurationErrors(t *testing.T) {
	const marker = "sensitive-test-marker"
	t.Run("environment", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Setenv("HTTP_MAX_HEADER_BYTES", marker)
		_, err := Read()
		if err == nil || !strings.Contains(err.Error(), "MaxHeaderBytes") || strings.Contains(err.Error(), marker) {
			t.Fatal("expected field name without input")
		}
	})
	t.Run("dotenv", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := os.WriteFile(".env", []byte("AUTH_ACCESS_SECRET=\""+marker+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := Read()
		if err == nil || !strings.Contains(err.Error(), ".env") || strings.Contains(err.Error(), marker) {
			t.Fatal("expected sanitized dotenv error")
		}
	})
}

func TestSessionLimitsConfiguration(t *testing.T) {
	cfg, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.SessionMaxPerAccount != 10 || cfg.Auth.SessionRevokeBatchSize != 100 {
		t.Fatal("unexpected session defaults")
	}
	for _, tc := range []struct{ field, value string }{
		{"AUTH_SESSION_MAX_PER_ACCOUNT", "0"},
		{"AUTH_SESSION_MAX_PER_ACCOUNT", "101"},
		{"AUTH_SESSION_REVOKE_BATCH_SIZE", "-1"},
		{"AUTH_SESSION_REVOKE_BATCH_SIZE", "501"},
	} {
		cfg, err := parseAuthTestConfig(map[string]string{tc.field: tc.value})
		if err != nil {
			t.Fatal(err)
		}
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Fatalf("expected validation error for %s", tc.field)
		}
	}
}
