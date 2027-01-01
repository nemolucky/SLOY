package redis

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
)

func TestOTPVerificationBudgetsIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := testutil.DisposableRedis(t, ctx)
	key := bytes.Repeat([]byte{7}, 32)
	ip := netip.MustParseAddr("192.0.2.70")
	otherIP := netip.MustParseAddr("2001:db8::1")
	newRepo := func(t *testing.T, global, perIP, email int) *RedisOTP {
		t.Helper()
		repo, err := NewRedisOTP(client, key, usecase.VerificationRateLimits{
			GlobalMax: global, GlobalWindow: time.Minute, IPMax: perIP, IPWindow: time.Minute,
			EmailMax: email, EmailWindow: time.Minute,
		})
		requireError(t, err, nil)
		requireError(t, client.Del(ctx, "auth:verify:global", "auth:verify:ip:"+ip.String(), "auth:verify:ip:"+otherIP.String()).Err(), nil)
		return repo
	}
	create := func(t *testing.T, repo *RedisOTP, email string, purpose domain.OTPPurpose) domain.OTPChallenge {
		t.Helper()
		now := time.Now().UTC()
		c := domain.OTPChallenge{ID: uuid.New(), Email: email, Purpose: purpose, CodeHash: "fixture",
			CreatedAt: now, ExpiresAt: now.Add(time.Minute)}
		if purpose != domain.OTPPurposeRegister {
			id := uuid.New()
			c.AccountID, c.AuthVersion = &id, 1
		}
		if purpose == domain.OTPPurposeDelete {
			id := uuid.New()
			c.SessionID = &id
		}
		requireError(t, repo.Create(ctx, c, time.Minute), nil)
		return c
	}
	expectLimited := func(t *testing.T, err error) {
		t.Helper()
		var limited *usecase.RateLimitError
		if !errors.As(err, &limited) || !limited.Verification || limited.RetryAfter <= 0 || limited.RetryAfter > time.Minute {
			t.Fatalf("unexpected verification limit result: %v", err)
		}
	}

	t.Run("unknown and expired spend global and IP budget", func(t *testing.T) {
		repo := newRepo(t, 2, 1, 10)
		c := create(t, repo, "expired@example.test", domain.OTPPurposeLogin)
		requireError(t, client.HSet(ctx, otpKey(c.ID), "expires_at", time.Now().Add(-time.Second).UnixMilli()).Err(), nil)
		unknown := uuid.New()
		_, err := repo.VerifyAndConsume(ctx, unknown, c.CodeHash, 5, nil, ip)
		requireError(t, err, domain.ErrOTPChallengeNotFound)
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 5, nil, ip)
		expectLimited(t, err)
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 5, nil, otherIP)
		requireError(t, err, domain.ErrOTPExpired)
		_, err = repo.VerifyAndConsume(ctx, unknown, c.CodeHash, 5, nil, netip.MustParseAddr("192.0.2.71"))
		expectLimited(t, err)
		for _, k := range []string{"auth:verify:global", "auth:verify:ip:" + ip.String(), "auth:verify:ip:" + otherIP.String()} {
			ttl, err := client.PTTL(ctx, k).Result()
			requireError(t, err, nil)
			if ttl <= 0 || ttl > time.Minute {
				t.Fatalf("verification counter has invalid TTL: %v", ttl)
			}
		}
		emailKey := "auth:verify:email:" + otpEmailHash(key, c.Email)
		count, err := client.Exists(ctx, otpKey(unknown), emailKey).Result()
		requireError(t, err, nil)
		if count != 0 {
			t.Fatal("unknown or expired challenge created challenge/email state")
		}
	})

	t.Run("email budget survives new challenges and is shared with ConfirmDelete", func(t *testing.T) {
		repo := newRepo(t, 10, 10, 2)
		const email = "shared@example.test"
		a := create(t, repo, email, domain.OTPPurposeLogin)
		b := create(t, repo, " SHARED@EXAMPLE.TEST ", domain.OTPPurposeRestore)
		_, err := repo.VerifyAndConsume(ctx, a.ID, "wrong", 5, nil, ip)
		requireError(t, err, domain.ErrInvalidOTP)
		_, err = repo.VerifyAndConsume(ctx, b.ID, "wrong", 5, nil, otherIP)
		requireError(t, err, domain.ErrInvalidOTP)
		c := create(t, repo, email, domain.OTPPurposeDelete)
		binding := &usecase.OTPDeletionBinding{AccountID: *c.AccountID, SessionID: *c.SessionID, AuthVersion: c.AuthVersion}
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 5, binding, ip)
		requireError(t, err, domain.ErrInvalidOTP)
		stored, err := repo.GetByID(ctx, c.ID)
		requireError(t, err, nil)
		if stored.Attempts != 0 {
			t.Fatal("an exhausted email budget reached the OTP comparison")
		}
		emailKey := "auth:verify:email:" + otpEmailHash(key, email)
		ttl, err := client.PTTL(ctx, emailKey).Result()
		requireError(t, err, nil)
		if ttl <= 0 || ttl > time.Minute {
			t.Fatalf("email key has invalid TTL: %v", ttl)
		}
		requireError(t, client.PExpire(ctx, emailKey, 20*time.Millisecond).Err(), nil)
		deadline := time.Now().Add(2 * time.Second)
		for {
			n, err := client.Exists(ctx, emailKey).Result()
			requireError(t, err, nil)
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("email budget did not expire")
			}
			time.Sleep(5 * time.Millisecond)
		}
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 5, binding, ip)
		requireError(t, err, nil)
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 5, binding, ip)
		requireError(t, err, domain.ErrOTPChallengeNotFound)
	})

	t.Run("global reservation is atomic across concurrent attempts", func(t *testing.T) {
		repo := newRepo(t, 3, 10, 10)
		start := make(chan struct{})
		results := make(chan error, 8)
		for range cap(results) {
			go func() {
				<-start
				_, err := repo.VerifyAndConsume(ctx, uuid.New(), "fixture", 5, nil, ip)
				results <- err
			}()
		}
		close(start)
		accepted := 0
		for range cap(results) {
			err := <-results
			if errors.Is(err, domain.ErrOTPChallengeNotFound) {
				accepted++
			} else {
				expectLimited(t, err)
			}
		}
		if accepted != 3 {
			t.Fatalf("global verification limit accepted %d attempts", accepted)
		}
	})
}
