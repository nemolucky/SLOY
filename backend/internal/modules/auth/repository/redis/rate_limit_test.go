package redis

import (
	"bytes"
	"context"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

func TestRedisOTPRateLimiterIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := disposableRedis(t, ctx)
	t.Run("fixed email window and IP limits", func(t *testing.T) {
		limiter, err := NewRedisOTPRateLimiter(client, bytes.Repeat([]byte{1}, 32))
		requireError(t, err, nil)
		const email = "rate@example.test"
		a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
		limits := usecase.OTPRateLimits{Cooldown: time.Minute, EmailPerHour: 2, IPMax: 1, IPWindow: time.Minute}
		_, err = limiter.Reserve(ctx, " RATE@example.test ", a, limits)
		requireError(t, err, nil)
		emailKey := "auth:rate:email:" + limiter.emailHash(email)
		before, err := client.PExpireTime(ctx, emailKey).Result()
		requireError(t, err, nil)
		wait, err := limiter.Reserve(ctx, email, b, limits)
		requireError(t, err, domain.ErrRateLimitExceeded)
		if wait <= 0 || wait > limits.Cooldown {
			t.Fatalf("cooldown retry: %s", wait)
		}
		wait, err = limiter.Reserve(ctx, "other@example.test", a, limits)
		requireError(t, err, domain.ErrRateLimitExceeded)
		if wait < 59*time.Second || wait > time.Minute {
			t.Fatalf("IP retry: %s", wait)
		}
		requireError(t, client.Del(ctx, "auth:cooldown:"+limiter.emailHash(email)).Err(), nil)
		_, err = limiter.Reserve(ctx, email, b, limits)
		requireError(t, err, nil)
		wait, err = limiter.Reserve(ctx, email, b, limits)
		requireError(t, err, domain.ErrRateLimitExceeded)
		if wait < 59*time.Minute || wait > time.Hour {
			t.Fatalf("email retry: %s", wait)
		}
		after, err := client.PExpireTime(ctx, emailKey).Result()
		requireError(t, err, nil)
		if before != after {
			t.Fatal("fixed window was extended")
		}
	})
	t.Run("concurrent reservations", func(t *testing.T) {
		limiter, err := NewRedisOTPRateLimiter(client, bytes.Repeat([]byte{2}, 32))
		requireError(t, err, nil)
		limits := usecase.OTPRateLimits{Cooldown: time.Second, EmailPerHour: 5, IPMax: 5, IPWindow: time.Minute}
		start, results := make(chan struct{}), make(chan error, 12)
		for range 12 {
			go func() {
				<-start
				_, err := limiter.Reserve(ctx, "parallel@example.test", netip.MustParseAddr("192.0.2.3"), limits)
				results <- err
			}()
		}
		close(start)
		accepted := 0
		for range 12 {
			if err := <-results; err == nil {
				accepted++
			} else {
				requireError(t, err, domain.ErrRateLimitExceeded)
			}
		}
		if accepted != 1 {
			t.Fatalf("accepted %d reservations", accepted)
		}
	})
}
