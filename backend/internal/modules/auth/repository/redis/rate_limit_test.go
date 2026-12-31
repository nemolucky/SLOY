package redis

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
)

func TestRedisOTPRateLimiterIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := testutil.DisposableRedis(t, ctx)
	t.Run("fixed email window and IP limits", func(t *testing.T) {
		limiter, err := NewRedisOTPRateLimiter(client, bytes.Repeat([]byte{1}, 32))
		requireError(t, err, nil)
		const email = "rate@example.test"
		a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
		limits := usecase.OTPRateLimits{GlobalMax: 300, GlobalWindow: time.Hour, Cooldown: time.Minute, EmailPerHour: 2, IPMax: 1, IPWindow: time.Minute}
		_, err = limiter.Reserve(ctx, " RATE@example.test ", a, limits)
		requireError(t, err, nil)
		emailKey := "auth:rate:email:" + otpEmailHash(limiter.emailKey, email)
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
		requireError(t, client.Del(ctx, "auth:cooldown:"+otpEmailHash(limiter.emailKey, email)).Err(), nil)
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
		limits := usecase.OTPRateLimits{GlobalMax: 300, GlobalWindow: time.Hour, Cooldown: time.Second, EmailPerHour: 5, IPMax: 5, IPWindow: time.Minute}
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

func TestOTPIssuanceGlobalBudgetIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := testutil.DisposableRedis(t, ctx)
	limiter, err := NewRedisOTPRateLimiter(client, bytes.Repeat([]byte{9}, 32))
	requireError(t, err, nil)
	limits := usecase.OTPRateLimits{Cooldown: time.Second, EmailPerHour: 5, GlobalMax: 2, GlobalWindow: time.Minute}
	start := make(chan struct{})
	results := make(chan error, 6)
	for i := range cap(results) {
		go func() {
			<-start
			wait, err := limiter.Reserve(ctx, fmt.Sprintf("global-%d@example.test", i), netip.MustParseAddr("192.0.2.1"), limits)
			if errors.Is(err, domain.ErrRateLimitExceeded) && (wait <= 0 || wait > limits.GlobalWindow) {
				err = fmt.Errorf("invalid global Retry-After: %s", wait)
			}
			results <- err
		}()
	}
	close(start)
	accepted := 0
	for range cap(results) {
		if err := <-results; err == nil {
			accepted++
		} else {
			requireError(t, err, domain.ErrRateLimitExceeded)
		}
	}
	if accepted != limits.GlobalMax {
		t.Fatalf("global limit accepted %d requests", accepted)
	}
	ttl, err := client.PTTL(ctx, "auth:rate:global").Result()
	requireError(t, err, nil)
	if ttl <= 0 || ttl > limits.GlobalWindow {
		t.Fatalf("unexpected issuance counter TTL: %s", ttl)
	}
	keys, err := client.Keys(ctx, "auth:rate:ip:*").Result()
	requireError(t, err, nil)
	if len(keys) != 0 {
		t.Fatal("disabled IP limit created a counter")
	}
}
