package config

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
)

// Deterministic fixtures are not credentials and must never be used by a service.
func fixtureSecret(seed byte) string {
	value := sha256.Sum256([]byte{seed})
	return base64.StdEncoding.EncodeToString(value[:])
}

func authTestEnv() map[string]string {
	return map[string]string{
		"S3_ACCESS_KEY":       "s3-test-access",
		"S3_SECRET_KEY":       "s3-test-secret",
		"AUTH_ACCESS_SECRET":  fixtureSecret(1),
		"AUTH_REFRESH_SECRET": fixtureSecret(51),
		"AUTH_OTP_SECRET":     fixtureSecret(101),
	}
}

func parseAuthTestConfig(overrides map[string]string) (Config, error) {
	values := authTestEnv()
	if overrides["APP_ENV"] == "production" {
		values["S3_TLS"] = "true"
	}
	for key, value := range overrides {
		values[key] = value
	}
	return env.ParseAsWithOptions[Config](env.Options{Environment: values})
}

func TestAuthAccountsMailDefaults(t *testing.T) {
	c, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if c.Environment != EnvironmentDevelopment || c.Auth.AccessTTL != 15*time.Minute || c.Auth.RefreshTTL != 720*time.Hour || c.Auth.OTPTTL != 5*time.Minute || c.Auth.OTPLength != 6 || c.Auth.OTPMaxAttempts != 5 || c.Auth.OTPResendInterval != time.Minute || c.Auth.OTPMaxSendsPerHour != 5 || c.Auth.CookieSecure || c.Auth.CookieSameSite != "lax" || c.Accounts.DeletionGracePeriod != 168*time.Hour || c.Mail.Provider != "log" {
		t.Fatal("unexpected Auth, Accounts or Mail defaults")
	}
	if c.Auth.AccessSecret != fixtureSecret(1) || c.Auth.RefreshSecret != fixtureSecret(51) || c.Auth.OTPSecret != fixtureSecret(101) {
		t.Fatal("secret fields were not loaded")
	}
}

func TestAuthAccountsMailOverrides(t *testing.T) {
	c, err := parseAuthTestConfig(map[string]string{
		"APP_ENV":              "production",
		"AUTH_ALLOWED_ORIGINS": "https://app.example.test",
		"AUTH_ACCESS_TTL":      "20m", "AUTH_REFRESH_TTL": "240h",
		"AUTH_OTP_TTL": "10m", "AUTH_OTP_LENGTH": "6",
		"AUTH_OTP_MAX_ATTEMPTS": "3", "AUTH_OTP_RESEND_INTERVAL": "90s",
		"AUTH_OTP_MAX_SENDS_PER_HOUR": "4",
		"AUTH_COOKIE_SECURE":          "true", "AUTH_COOKIE_SAME_SITE": "strict",
		"ACCOUNTS_DELETION_GRACE_PERIOD": "240h", "MAIL_PROVIDER": "smtp",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if c.Environment != EnvironmentProduction || c.Auth.AccessTTL != 20*time.Minute || c.Auth.RefreshTTL != 240*time.Hour || c.Auth.OTPTTL != 10*time.Minute || c.Auth.OTPLength != 6 || c.Auth.OTPMaxAttempts != 3 || c.Auth.OTPResendInterval != 90*time.Second || c.Auth.OTPMaxSendsPerHour != 4 || !c.Auth.CookieSecure || c.Auth.CookieSameSite != "strict" || c.Accounts.DeletionGracePeriod != 240*time.Hour || c.Mail.Provider != "smtp" {
		t.Fatal("Auth, Accounts or Mail overrides were not applied")
	}
}

func TestAuthAllowedOrigins(t *testing.T) {
	want := []string{"http://localhost:5173", "https://app.example.test"}
	for _, value := range []string{"", strings.Join(want, ",")} {
		c, err := parseAuthTestConfig(map[string]string{"AUTH_ALLOWED_ORIGINS": value})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.validate(); err != nil {
			t.Fatal(err)
		}
		if (value == "" && len(c.Auth.AllowedOrigins) != 0) || (value != "" && !slices.Equal(c.Auth.AllowedOrigins, want)) {
			t.Fatal("unexpected allowlist")
		}
	}
}

func TestAnonymizationConfig(t *testing.T) {
	defaults, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !defaults.Accounts.AnonymizationEnabled || defaults.Accounts.AnonymizationInterval != time.Hour ||
		defaults.Accounts.AnonymizationBatchSize != 100 {
		t.Fatal("incorrect anonymization defaults")
	}
	disabled, err := parseAuthTestConfig(map[string]string{"ACCOUNTS_ANONYMIZATION_ENABLED": "false"})
	if err != nil || disabled.Accounts.AnonymizationEnabled {
		t.Fatalf("cannot disable anonymization: %v", err)
	}
}

func TestAuthAccountsInvalidValues(t *testing.T) {
	cases := []struct{ key, value string }{
		{"APP_ENV", "prodution"},
		{"ACCOUNTS_ANONYMIZATION_INTERVAL", "0s"}, {"ACCOUNTS_ANONYMIZATION_BATCH_SIZE", "0"},
		{"AUTH_ALLOWED_ORIGINS", "*"}, {"AUTH_ALLOWED_ORIGINS", "https://*.example.test"},
		{"AUTH_ALLOWED_ORIGINS", "null"}, {"AUTH_ALLOWED_ORIGINS", "https://example.test/"},
		{"AUTH_ALLOWED_ORIGINS", "https://example.test:65536"}, {"AUTH_ALLOWED_ORIGINS", "https://user@example.test"},
		{"AUTH_ALLOWED_ORIGINS", "ftp://example.test"},
		{"AUTH_ACCESS_TTL", "0s"}, {"AUTH_ACCESS_TTL", "-1m"},
		{"AUTH_REFRESH_TTL", "0s"}, {"AUTH_REFRESH_TTL", "-1h"},
		{"AUTH_OTP_IP_MAX", "0"}, {"AUTH_OTP_IP_WINDOW", "0s"},
		{"AUTH_OTP_IP_MAX", "-1"}, {"AUTH_OTP_IP_WINDOW", "-1s"},
		{"AUTH_OTP_TTL", "0s"}, {"AUTH_OTP_TTL", "-1s"},
		{"AUTH_OTP_RESEND_INTERVAL", "0s"}, {"AUTH_OTP_RESEND_INTERVAL", "-1s"},
		{"AUTH_OTP_LENGTH", "5"}, {"AUTH_OTP_LENGTH", "7"}, {"AUTH_OTP_LENGTH", "8"}, {"AUTH_OTP_LENGTH", "9"},
		{"AUTH_OTP_MAX_ATTEMPTS", "0"}, {"AUTH_OTP_MAX_ATTEMPTS", "-1"},
		{"AUTH_OTP_MAX_SENDS_PER_HOUR", "0"}, {"AUTH_OTP_MAX_SENDS_PER_HOUR", "-1"},
		{"AUTH_COOKIE_SAME_SITE", "invalid"},
		{"ACCOUNTS_DELETION_GRACE_PERIOD", "0s"}, {"ACCOUNTS_DELETION_GRACE_PERIOD", "-1h"},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%s/%d", tc.key, i), func(t *testing.T) {
			c, err := parseAuthTestConfig(map[string]string{tc.key: tc.value})
			if err != nil {
				t.Fatal(err)
			}
			if err := c.validate(); err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected validation error naming %s", tc.key)
			}
		})
	}
}

func TestAuthInvalidTypes(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"AUTH_ACCESS_TTL", "invalid"}, {"AUTH_REFRESH_TTL", "999999999999999h"},
		{"AUTH_OTP_TTL", "invalid"}, {"AUTH_OTP_RESEND_INTERVAL", "invalid"},
		{"AUTH_OTP_LENGTH", "six"}, {"AUTH_OTP_MAX_ATTEMPTS", "five"},
		{"AUTH_OTP_MAX_SENDS_PER_HOUR", "many"}, {"AUTH_COOKIE_SECURE", "invalid"},
		{"ACCOUNTS_DELETION_GRACE_PERIOD", "invalid"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if _, err := parseAuthTestConfig(map[string]string{tc.key: tc.value}); err == nil {
				t.Fatal("expected env parsing error")
			}
		})
	}
}

func TestAuthSecretValidation(t *testing.T) {
	for _, key := range []string{"AUTH_ACCESS_SECRET", "AUTH_REFRESH_SECRET", "AUTH_OTP_SECRET"} {
		for i, value := range []string{
			"", "placeholder", strings.Repeat("a", 32),
			base64.StdEncoding.EncodeToString(make([]byte, 31)),
			base64.StdEncoding.EncodeToString(make([]byte, 32)),
			" " + fixtureSecret(1), fixtureSecret(1) + "\n",
		} {
			t.Run(fmt.Sprintf("%s/%d", key, i), func(t *testing.T) {
				c, err := parseAuthTestConfig(map[string]string{key: value})
				if err != nil {
					t.Fatal(err)
				}
				err = c.validate()
				if err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("expected secret validation error naming %s", key)
				}
				if value != "" && strings.Contains(err.Error(), value) {
					t.Fatal("secret value leaked in validation error")
				}
			})
		}
	}
	for _, pair := range [][2]string{
		{"AUTH_ACCESS_SECRET", "AUTH_REFRESH_SECRET"},
		{"AUTH_ACCESS_SECRET", "AUTH_OTP_SECRET"},
		{"AUTH_REFRESH_SECRET", "AUTH_OTP_SECRET"},
	} {
		c, err := parseAuthTestConfig(map[string]string{pair[0]: fixtureSecret(201), pair[1]: fixtureSecret(201)})
		if err != nil {
			t.Fatal(err)
		}
		err = c.validate()
		if err == nil || !strings.Contains(err.Error(), pair[0]) || !strings.Contains(err.Error(), pair[1]) {
			t.Fatal("expected duplicate secret error naming both parameters")
		}
		if strings.Contains(err.Error(), fixtureSecret(201)) {
			t.Fatal("secret leaked in duplicate error")
		}
	}
}

func TestEnvironmentCookieMailRules(t *testing.T) {
	for _, tc := range []struct {
		env, secure, sameSite, provider string
		valid                           bool
	}{
		{"development", "false", "lax", "log", true},
		{"test", "false", "strict", "log", true},
		{"staging", "true", "lax", "smtp", true},
		{"staging", "true", "lax", "log", false},
		{"production", "true", "lax", "smtp", true},
		{"production", "false", "lax", "smtp", false},
		{"production", "true", "strict", "log", false},
		{"production", "true", "strict", "LOG", false},
		{"production", "true", "strict", " log ", false},
		{"production", "true", "strict", "", false},
		{"production", "true", "strict", " ", false},
		{"production", "true", "none", "smtp", true},
		{"development", "false", "none", "log", false},
		{"development", "true", "none", "log", true},
	} {
		t.Run(strings.Join([]string{tc.env, tc.secure, tc.sameSite, tc.provider}, "/"), func(t *testing.T) {
			c, err := parseAuthTestConfig(map[string]string{
				"AUTH_ALLOWED_ORIGINS": "https://app.example.test", "APP_ENV": tc.env, "AUTH_COOKIE_SECURE": tc.secure,
				"AUTH_COOKIE_SAME_SITE": tc.sameSite, "MAIL_PROVIDER": tc.provider,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := c.validate(); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func prepareReadTest(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	keys := []string{
		"APP_ENV", "S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_TLS", "S3_ENDPOINT", "S3_BUCKET", "S3_AUTO_CREATE_BUCKET", "S3_OPERATION_TIMEOUT", "AUTH_ACCESS_SECRET", "AUTH_REFRESH_SECRET", "AUTH_OTP_SECRET",
		"AUTH_ACCESS_TTL", "AUTH_REFRESH_TTL", "AUTH_OTP_TTL", "AUTH_OTP_LENGTH",
		"AUTH_OTP_MAX_ATTEMPTS", "AUTH_OTP_RESEND_INTERVAL", "AUTH_OTP_MAX_SENDS_PER_HOUR",
		"AUTH_COOKIE_SECURE", "AUTH_COOKIE_SAME_SITE", "ACCOUNTS_DELETION_GRACE_PERIOD", "MAIL_PROVIDER",
	}
	for _, key := range keys {
		t.Setenv(key, "") // Registers restoration of the original process environment.
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadDotEnvAndProcessPrecedence(t *testing.T) {
	prepareReadTest(t)
	values := authTestEnv()
	values["AUTH_ACCESS_TTL"] = "10m"
	values["AUTH_COOKIE_SAME_SITE"] = "strict"
	values["ACCOUNTS_DELETION_GRACE_PERIOD"] = "240h"
	var contents strings.Builder
	for key, value := range values {
		fmt.Fprintf(&contents, "%s=%s\n", key, value)
	}
	if err := os.WriteFile(filepath.Join(".", ".env"), []byte(contents.String()), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_ACCESS_TTL", "20m")
	t.Setenv("AUTH_ACCESS_SECRET", fixtureSecret(151))
	c, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if c.Auth.AccessTTL != 20*time.Minute || c.Auth.AccessSecret != fixtureSecret(151) || c.Auth.RefreshSecret != fixtureSecret(51) || c.Auth.CookieSameSite != "strict" || c.Accounts.DeletionGracePeriod != 240*time.Hour {
		t.Fatal(".env values or process precedence were not respected")
	}
}

func TestReadProductionGuards(t *testing.T) {
	for _, tc := range []struct{ secure, provider, want string }{
		{"false", "smtp", "AUTH_COOKIE_SECURE"},
		{"true", "log", "MAIL_PROVIDER"},
		{"true", "smtp", ""},
	} {
		t.Run(tc.secure+"/"+tc.provider, func(t *testing.T) {
			prepareReadTest(t)
			for key, value := range authTestEnv() {
				t.Setenv(key, value)
			}
			t.Setenv("APP_ENV", "production")
			t.Setenv("S3_TLS", "true")
			t.Setenv("AUTH_ALLOWED_ORIGINS", "https://app.example.test")
			t.Setenv("AUTH_COOKIE_SECURE", tc.secure)
			t.Setenv("MAIL_PROVIDER", tc.provider)
			c, err := Read()
			if tc.want == "" {
				if err != nil || c == nil {
					t.Fatalf("production config: %v", err)
				}
			} else if c != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected nil config and validation error naming %s", tc.want)
			}
		})
	}
}

func TestReadRequiresSecretsWithoutDotEnv(t *testing.T) {
	prepareReadTest(t)
	c, err := Read()
	if c != nil || err == nil || !strings.Contains(err.Error(), "AUTH_ACCESS_SECRET") {
		t.Fatal("expected missing secret error and nil config")
	}
}

func TestOTPBudgetConfiguration(t *testing.T) {
	cfg, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Auth.CookieSecure = true
	cfg.Auth.AllowedOrigins = []string{"https://app.example.test"}
	if err := cfg.Auth.validate(true); err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.OTPIPMax != 20 || cfg.Auth.OTPIPWindow != time.Hour ||
		cfg.Auth.OTPGlobalMax != 300 || cfg.Auth.OTPGlobalWindow != time.Hour ||
		cfg.Auth.VerifyEmailMax != 15 || cfg.Auth.VerifyEmailWindow != 15*time.Minute ||
		cfg.Auth.VerifyIPMax != 60 || cfg.Auth.VerifyIPWindow != 15*time.Minute ||
		cfg.Auth.VerifyGlobalMax != 3000 || cfg.Auth.VerifyGlobalWindow != 15*time.Minute {
		t.Fatal("unexpected OTP rate limit defaults")
	}
	for _, tc := range []struct {
		name    string
		disable func(*AuthConfig)
	}{
		{"issuance IP", func(c *AuthConfig) { c.OTPIPMax, c.OTPIPWindow = 0, 0 }},
		{"verification IP", func(c *AuthConfig) { c.VerifyIPMax, c.VerifyIPWindow = 0, 0 }},
		{"issuance global", func(c *AuthConfig) { c.OTPGlobalMax, c.OTPGlobalWindow = 0, 0 }},
		{"verification global", func(c *AuthConfig) { c.VerifyGlobalMax, c.VerifyGlobalWindow = 0, 0 }},
		{"verification email", func(c *AuthConfig) { c.VerifyEmailMax, c.VerifyEmailWindow = 0, 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := cfg.Auth
			tc.disable(&copy)
			if err := copy.validate(true); err == nil {
				t.Fatal("production accepted a disabled budget")
			}
		})
	}
	disabled, err := parseAuthTestConfig(map[string]string{
		"AUTH_OTP_IP_MAX": "0", "AUTH_OTP_IP_WINDOW": "0s",
		"AUTH_VERIFY_IP_MAX": "0", "AUTH_VERIFY_IP_WINDOW": "0s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := disabled.Auth.validate(false); err != nil {
		t.Fatal(err)
	}
	disabled.Auth.VerifyIPMax = 1
	if err := disabled.Auth.validate(false); err == nil {
		t.Fatal("development accepted a partial IP budget")
	}
}
