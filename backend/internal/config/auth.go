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
	AllowedOrigins     []string      `env:"AUTH_ALLOWED_ORIGINS"`
	OTPIPMax           int           `env:"AUTH_OTP_IP_MAX"`
	OTPIPWindow        time.Duration `env:"AUTH_OTP_IP_WINDOW"`
	JWTIssuer          string        `env:"AUTH_JWT_ISSUER" envDefault:"sloy"`
	JWTAudience        string        `env:"AUTH_JWT_AUDIENCE" envDefault:"sloy-api"`
	AccessSecret       string        `env:"AUTH_ACCESS_SECRET"`
	RefreshSecret      string        `env:"AUTH_REFRESH_SECRET"`
	OTPSecret          string        `env:"AUTH_OTP_SECRET"`
	AccessTTL          time.Duration `env:"AUTH_ACCESS_TTL" envDefault:"15m"`
	RefreshTTL         time.Duration `env:"AUTH_REFRESH_TTL" envDefault:"720h"`
	OTPTTL             time.Duration `env:"AUTH_OTP_TTL" envDefault:"5m"`
	OTPLength          int           `env:"AUTH_OTP_LENGTH" envDefault:"6"`
	OTPMaxAttempts     int           `env:"AUTH_OTP_MAX_ATTEMPTS" envDefault:"5"`
	OTPResendInterval  time.Duration `env:"AUTH_OTP_RESEND_INTERVAL" envDefault:"60s"`
	OTPMaxSendsPerHour int           `env:"AUTH_OTP_MAX_SENDS_PER_HOUR" envDefault:"5"`
	CookieSecure       bool          `env:"AUTH_COOKIE_SECURE" envDefault:"false"`
	CookieSameSite     string        `env:"AUTH_COOKIE_SAME_SITE" envDefault:"lax"`
}

func (c AuthConfig) validate(production bool) error {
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
	if c.OTPMaxAttempts <= 0 {
		return fmt.Errorf("AUTH_OTP_MAX_ATTEMPTS must be positive")
	}
	if c.OTPMaxSendsPerHour <= 0 {
		return fmt.Errorf("AUTH_OTP_MAX_SENDS_PER_HOUR must be positive")
	}
	if (c.OTPIPMax != 0 || c.OTPIPWindow != 0) && (c.OTPIPMax <= 0 || c.OTPIPWindow < time.Millisecond) {
		return fmt.Errorf("AUTH_OTP_IP_MAX and AUTH_OTP_IP_WINDOW must be configured together with positive values")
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
	for _, origin := range c.AllowedOrigins {
		if _, ok := httporigin.Parse(origin, false); !ok {
			return fmt.Errorf("AUTH_ALLOWED_ORIGINS must contain comma-separated HTTP(S) origins without paths")
		}
	}
	return c.validateSecrets()
}

func (c AuthConfig) validateSecrets() error {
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
		if previous, exists := seen[string(decoded)]; exists {
			return fmt.Errorf("%s must differ from %s", secret.name, previous)
		}
		seen[string(decoded)] = secret.name
	}
	return nil
}
