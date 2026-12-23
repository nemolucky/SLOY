package repository

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/redis/go-redis/v9"
)

func disposableRedis(t *testing.T, ctx context.Context) *redis.Client {
	t.Helper()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "--detach", "--rm", "--publish", "127.0.0.1::6379", "redis:7-alpine")
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("remove Redis container: %v: %s", err, out)
		}
	})
	client := redis.NewClient(&redis.Options{Addr: docker("port", id, "6379/tcp"), ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	for client.Ping(ctx).Err() != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	return client
}

func requireError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRedisOTPIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := disposableRedis(t, ctx)
	repo := NewRedisOTP(client)
	create := func(t *testing.T, purpose domain.OTPPurpose, ttl time.Duration) domain.OTPChallenge {
		t.Helper()
		now, err := client.Time(ctx).Result()
		requireError(t, err, nil)
		now = now.UTC().Truncate(time.Millisecond)
		c := domain.OTPChallenge{ID: uuid.New(), Email: "otp@example.test", Purpose: purpose, CodeHash: "fixture-digest", CreatedAt: now, ExpiresAt: now.Add(ttl)}
		if purpose == domain.OTPPurposeDelete || purpose == domain.OTPPurposeRestore {
			account, session := uuid.New(), uuid.New()
			c.AccountID = &account
			if purpose == domain.OTPPurposeDelete {
				c.SessionID = &session
			}
		}
		requireError(t, repo.Create(ctx, c, ttl), nil)
		return c
	}
	t.Run("storage expiry and collision", func(t *testing.T) {
		c := create(t, domain.OTPPurposeRegister, 250*time.Millisecond)
		duplicate := c
		duplicate.CodeHash = "different"
		requireError(t, repo.Create(ctx, duplicate, time.Minute), domain.ErrOTPChallengeAlreadyExists)
		loaded, err := repo.GetByID(ctx, c.ID)
		requireError(t, err, nil)
		if loaded.CodeHash != c.CodeHash || !loaded.CreatedAt.Equal(c.CreatedAt) || !loaded.ExpiresAt.Equal(c.ExpiresAt) || loaded.AccountID != nil {
			t.Fatal("wrong stored fields")
		}
		ttl, err := client.PTTL(ctx, otpKey(c.ID)).Result()
		requireError(t, err, nil)
		if ttl <= 0 || ttl > 250*time.Millisecond {
			t.Fatalf("unexpected TTL: %s", ttl)
		}
		until := time.Now().Add(2 * time.Second)
		for {
			_, err = repo.GetByID(ctx, c.ID)
			if errors.Is(err, domain.ErrOTPChallengeNotFound) {
				break
			}
			requireError(t, err, nil)
			if time.Now().After(until) {
				t.Fatal("challenge did not expire")
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 2, nil)
		requireError(t, err, domain.ErrOTPChallengeNotFound)
	})
	t.Run("attempts and TTL", func(t *testing.T) {
		c := create(t, domain.OTPPurposeLogin, time.Minute)
		before, err := client.PExpireTime(ctx, otpKey(c.ID)).Result()
		requireError(t, err, nil)
		_, err = repo.VerifyAndConsume(ctx, c.ID, "bad", 2, nil)
		requireError(t, err, domain.ErrInvalidOTP)
		stored, err := repo.GetByID(ctx, c.ID)
		requireError(t, err, nil)
		after, err := client.PExpireTime(ctx, otpKey(c.ID)).Result()
		requireError(t, err, nil)
		if before != after || stored.Attempts != 1 {
			t.Fatal("attempt count or expiry incorrect")
		}
		_, err = repo.VerifyAndConsume(ctx, c.ID, "bad", 2, nil)
		requireError(t, err, domain.ErrOTPAttemptsExceeded)
		_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 2, nil)
		requireError(t, err, domain.ErrOTPAttemptsExceeded)
	})
	t.Run("purposes and bindings", func(t *testing.T) {
		c := create(t, domain.OTPPurposeDelete, time.Minute)
		_, err := repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 3, nil)
		requireError(t, err, domain.ErrOTPPurposeMismatch)
		for _, binding := range []usecase.OTPDeletionBinding{
			{AccountID: uuid.New(), SessionID: *c.SessionID},
			{AccountID: *c.AccountID, SessionID: uuid.New()},
		} {
			_, err = repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 3, &binding)
			requireError(t, err, domain.ErrOTPBindingMismatch)
		}
		confirmed, err := repo.VerifyAndConsume(ctx, c.ID, c.CodeHash, 3, &usecase.OTPDeletionBinding{AccountID: *c.AccountID, SessionID: *c.SessionID})
		requireError(t, err, nil)
		if confirmed.ID != c.ID || confirmed.Attempts != 0 || *confirmed.AccountID != *c.AccountID || *confirmed.SessionID != *c.SessionID {
			t.Fatal("incorrect confirmed binding")
		}
		_, err = repo.GetByID(ctx, c.ID)
		requireError(t, err, domain.ErrOTPChallengeNotFound)
	})
	t.Run("concurrent attempts and consumption", func(t *testing.T) {
		for _, correct := range []bool{false, true} {
			c := create(t, domain.OTPPurposeRestore, time.Minute)
			hash := domain.Secret("wrong")
			if correct {
				hash = c.CodeHash
			}
			const workers = 12
			start, results := make(chan struct{}), make(chan error, workers)
			for range workers {
				go func() { <-start; _, err := repo.VerifyAndConsume(ctx, c.ID, hash, 4, nil); results <- err }()
			}
			close(start)
			success := 0
			for range workers {
				err := <-results
				if err == nil {
					success++
					continue
				}
				if correct {
					requireError(t, err, domain.ErrOTPChallengeNotFound)
				} else if !errors.Is(err, domain.ErrInvalidOTP) {
					requireError(t, err, domain.ErrOTPAttemptsExceeded)
				}
			}
			if correct && success != 1 || !correct && success != 0 {
				t.Fatalf("unexpected successes: %d", success)
			}
			if !correct {
				stored, err := repo.GetByID(ctx, c.ID)
				requireError(t, err, nil)
				if stored.Attempts != 4 {
					t.Fatalf("attempts = %d", stored.Attempts)
				}
				requireError(t, repo.Delete(ctx, c.ID), nil)
			}
		}
	})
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
	t.Run("Redis failures are not invalid OTP", func(t *testing.T) {
		canceled, stop := context.WithCancel(ctx)
		stop()
		_, err := repo.VerifyAndConsume(canceled, uuid.New(), "fixture", 1, nil)
		requireError(t, err, context.Canceled)
	})
}
