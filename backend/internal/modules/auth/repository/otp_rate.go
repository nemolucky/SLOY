package repository

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/redis/go-redis/v9"
)

//go:embed lua/reserve_otp.lua
var reserveOTPScript string

type RedisOTPRateLimiter struct {
	client   *redis.Client
	emailKey []byte
	reserve  *redis.Script
}

var _ usecase.OTPRateLimiter = (*RedisOTPRateLimiter)(nil)

func NewRedisOTPRateLimiter(client *redis.Client, emailKey []byte) (*RedisOTPRateLimiter, error) {
	if len(emailKey) < 32 {
		return nil, fmt.Errorf("auth: email HMAC key must contain at least 32 bytes")
	}
	return &RedisOTPRateLimiter{client: client, emailKey: append([]byte(nil), emailKey...), reserve: redis.NewScript(reserveOTPScript)}, nil
}

func (r *RedisOTPRateLimiter) emailHash(email string) string {
	mac := hmac.New(sha256.New, r.emailKey)
	_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
	return hex.EncodeToString(mac.Sum(nil))
}

func (r *RedisOTPRateLimiter) Reserve(ctx context.Context, email string, ip netip.Addr, limits usecase.OTPRateLimits) (time.Duration, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !ip.IsValid() || ip.Zone() != "" ||
		limits.Cooldown.Milliseconds() < 1 || limits.EmailPerHour <= 0 || limits.IPMax <= 0 || limits.IPWindow.Milliseconds() < 1 {
		return 0, fmt.Errorf("auth: invalid OTP rate limit parameters")
	}
	hash := r.emailHash(email)
	keys := []string{"auth:cooldown:" + hash, "auth:rate:email:" + hash, "auth:rate:ip:" + ip.Unmap().String()}
	wait, err := r.reserve.Run(ctx, r.client, keys, limits.Cooldown.Milliseconds(),
		limits.EmailPerHour, time.Hour.Milliseconds(), limits.IPMax, limits.IPWindow.Milliseconds()).Int64()
	if err != nil {
		return 0, fmt.Errorf("auth: reserve OTP delivery: %w", err)
	}
	if wait > 0 {
		return time.Duration(wait) * time.Millisecond, domain.ErrRateLimitExceeded
	}
	return 0, nil
}
