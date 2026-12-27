package config

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/pkg/httporigin"
)

type AuthConfig struct {
	SessionMaxPerAccount   int           `env:"AUTH_SESSION_MAX_PER_ACCOUNT" envDefault:"10"`
	SessionRevokeBatchSize int           `env:"AUTH_SESSION_REVOKE_BATCH_SIZE" envDefault:"100"`
	AllowedOrigins         []string      `env:"AUTH_ALLOWED_ORIGINS"`
	OTPIPMax               int           `env:"AUTH_OTP_IP_MAX" envDefault:"20"`
	OTPIPWindow            time.Duration `env:"AUTH_OTP_IP_WINDOW" envDefault:"1h"`
	OTPGlobalMax           int           `env:"AUTH_OTP_GLOBAL_MAX" envDefault:"300"`
	OTPGlobalWindow        time.Duration `env:"AUTH_OTP_GLOBAL_WINDOW" envDefault:"1h"`
	VerifyEmailMax         int           `env:"AUTH_VERIFY_EMAIL_MAX" envDefault:"15"`
	VerifyEmailWindow      time.Duration `env:"AUTH_VERIFY_EMAIL_WINDOW" envDefault:"15m"`
	VerifyIPMax            int           `env:"AUTH_VERIFY_IP_MAX" envDefault:"60"`
	VerifyIPWindow         time.Duration `env:"AUTH_VERIFY_IP_WINDOW" envDefault:"15m"`
	VerifyGlobalMax        int           `env:"AUTH_VERIFY_GLOBAL_MAX" envDefault:"3000"`
	VerifyGlobalWindow     time.Duration `env:"AUTH_VERIFY_GLOBAL_WINDOW" envDefault:"15m"`
	JWTIssuer              string        `env:"AUTH_JWT_ISSUER" envDefault:"sloy"`
	JWTAudience            string        `env:"AUTH_JWT_AUDIENCE" envDefault:"sloy-api"`
	AccessSecret           string        `env:"AUTH_ACCESS_SECRET"`
	RefreshSecret          string        `env:"AUTH_REFRESH_SECRET"`
	OTPSecret              string        `env:"AUTH_OTP_SECRET"`
	AccessTTL              time.Duration `env:"AUTH_ACCESS_TTL" envDefault:"15m"`
	RefreshTTL             time.Duration `env:"AUTH_REFRESH_TTL" envDefault:"720h"`
	OTPTTL                 time.Duration `env:"AUTH_OTP_TTL" envDefault:"5m"`
	OTPLength              int           `env:"AUTH_OTP_LENGTH" envDefault:"6"`
	OTPMaxAttempts         int           `env:"AUTH_OTP_MAX_ATTEMPTS" envDefault:"5"`
	OTPResendInterval      time.Duration `env:"AUTH_OTP_RESEND_INTERVAL" envDefault:"60s"`
	OTPMaxSendsPerHour     int           `env:"AUTH_OTP_MAX_SENDS_PER_HOUR" envDefault:"5"`
	CookieSecure           bool          `env:"AUTH_COOKIE_SECURE" envDefault:"false"`
	CookieSameSite         string        `env:"AUTH_COOKIE_SAME_SITE" envDefault:"lax"`
}

func (c AuthConfig) validate(production bool) error {
	if c.SessionMaxPerAccount < 1 || c.SessionMaxPerAccount > 100 {
		return fmt.Errorf("AUTH_SESSION_MAX_PER_ACCOUNT must be between 1 and 100")
	}
	if c.SessionRevokeBatchSize < 1 || c.SessionRevokeBatchSize > 500 {
		return fmt.Errorf("AUTH_SESSION_REVOKE_BATCH_SIZE must be between 1 and 500")
	}

	if strings.TrimSpace(c.JWTIssuer) == "" || strings.TrimSpace(c.JWTAudience) == "" {
		return fmt.Errorf("AUTH_JWT_ISSUER and AUTH_JWT_AUDIENCE must not be blank")
	}
	if c.AccessTTL < time.Second {
		return fmt.Errorf("AUTH_ACCESS_TTL must be at least one second")
	}
	if c.RefreshTTL < time.Second {
		return fmt.Errorf("AUTH_REFRESH_TTL must be at least one second")
	}
	for _, field := range []struct {
		name  string
		value time.Duration
	}{
		{"AUTH_OTP_TTL", c.OTPTTL},
		{"AUTH_OTP_RESEND_INTERVAL", c.OTPResendInterval},
	} {
		if field.value <= 0 {
			return fmt.Errorf("%s must be positive", field.name)
		}
	}
	if c.OTPLength != domain.OTPLength {
		return fmt.Errorf("AUTH_OTP_LENGTH must be 6")
	}
	if c.OTPResendInterval < time.Millisecond {
		return fmt.Errorf("AUTH_OTP_RESEND_INTERVAL must be at least one millisecond")
	}
	if c.OTPMaxAttempts <= 0 {
		return fmt.Errorf("AUTH_OTP_MAX_ATTEMPTS must be positive")
	}
	if c.OTPMaxSendsPerHour <= 0 {
		return fmt.Errorf("AUTH_OTP_MAX_SENDS_PER_HOUR must be positive")
	}
	for _, limit := range []struct {
		prefix   string
		max      int
		window   time.Duration
		optional bool
	}{
		{"AUTH_OTP_IP", c.OTPIPMax, c.OTPIPWindow, !production},
		{"AUTH_OTP_GLOBAL", c.OTPGlobalMax, c.OTPGlobalWindow, false},
		{"AUTH_VERIFY_EMAIL", c.VerifyEmailMax, c.VerifyEmailWindow, false},
		{"AUTH_VERIFY_IP", c.VerifyIPMax, c.VerifyIPWindow, !production},
		{"AUTH_VERIFY_GLOBAL", c.VerifyGlobalMax, c.VerifyGlobalWindow, false},
	} {
		if limit.optional && limit.max == 0 && limit.window == 0 {
			continue
		}
		if limit.max <= 0 || limit.window < time.Millisecond {
			return fmt.Errorf("%s_MAX and %s_WINDOW must be configured together with positive values", limit.prefix, limit.prefix)
		}
	}

	switch c.CookieSameSite {
	case "lax", "strict", "none":
	default:
		return fmt.Errorf("AUTH_COOKIE_SAME_SITE must be lax, strict or none")
	}
	if production && !c.CookieSecure {
		return fmt.Errorf("AUTH_COOKIE_SECURE must be true in production")
	}
	if c.CookieSameSite == "none" && !c.CookieSecure {
		return fmt.Errorf("AUTH_COOKIE_SECURE must be true when AUTH_COOKIE_SAME_SITE is none")
	}
	if production && len(c.AllowedOrigins) == 0 {
		return fmt.Errorf("AUTH_ALLOWED_ORIGINS must explicitly list HTTPS origins in production")
	}
	for _, origin := range c.AllowedOrigins {
		parsed, ok := httporigin.Parse(origin, false)
		if !ok {
			return fmt.Errorf("AUTH_ALLOWED_ORIGINS must contain comma-separated HTTP(S) origins without paths")
		}
		if production && !strings.HasPrefix(parsed, "https://") {
			return fmt.Errorf("AUTH_ALLOWED_ORIGINS must use HTTPS in production")
		}
	}
	return c.validateSecrets(production)
}

func (c AuthConfig) validateSecrets(production bool) error {
	secrets := []struct{ name, value string }{
		{"AUTH_ACCESS_SECRET", c.AccessSecret},
		{"AUTH_REFRESH_SECRET", c.RefreshSecret},
		{"AUTH_OTP_SECRET", c.OTPSecret},
	}
	seen := make(map[string]string, len(secrets))
	for _, secret := range secrets {
		decoded, err := base64.StdEncoding.Strict().DecodeString(secret.value)
		if err != nil || len(decoded) < 32 || strings.ContainsAny(secret.value, " \t\r\n") {
			return fmt.Errorf("%s must be Base64 encoding of at least 32 cryptographically random bytes", secret.name)
		}
		if bytes.Equal(decoded, bytes.Repeat(decoded[:1], len(decoded))) {
			return fmt.Errorf("%s must not consist of a repeated byte", secret.name)
		}
		if production && isPlaceholderSecret(decoded) {
			return fmt.Errorf("%s must not use a predictable or placeholder value", secret.name)
		}
		if previous, exists := seen[string(decoded)]; exists {
			return fmt.Errorf("%s must differ from %s", secret.name, previous)
		}
		seen[string(decoded)] = secret.name
	}
	return nil
}

func isPlaceholderSecret(value []byte) bool {
	lower := strings.ToLower(string(value))
	for _, prefix := range []string{"change-me", "change_me", "changeme", "replace-me", "replace_me", "example-", "example_", "placeholder", "your-secret", "your_secret"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	ascending, descending := true, true
	for i := 1; i < len(value); i++ {
		ascending = ascending && value[i] == value[i-1]+1
		descending = descending && value[i] == value[i-1]-1
	}
	if ascending || descending {
		return true
	}
	for period := 2; period <= 8; period++ {
		if bytes.Equal(value[:len(value)-period], value[period:]) {
			return true
		}
	}
	return false
}
