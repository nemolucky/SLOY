package redis

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"github.com/redis/go-redis/v9"
)

func TestRedisSessionLimitsIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	client := testutil.DisposableRedis(t, ctx)
	repo := NewRedisSessions(client, 10, 4)
	clock, err := client.Time(ctx).Result()
	requireError(t, err, nil)
	now := clock.UTC().Truncate(time.Millisecond)
	newSession := func(account uuid.UUID, order int) domain.Session {
		created := now.Add(time.Duration(order-100) * time.Second)
		return domain.Session{ID: uuid.New(), AccountID: account, AuthVersion: 1,
			RefreshTokenHash: domain.Secret(strings.Repeat("a", 64)), CSRFToken: "fixture",
			CreatedAt: created, LastRefreshedAt: created, ExpiresAt: now.Add(time.Hour)}
	}
	count := func(t *testing.T, account uuid.UUID, want int64) {
		t.Helper()
		got, err := client.ZCard(ctx, sessionIndexKey(account)).Result()
		requireError(t, err, nil)
		if got != want {
			t.Fatalf("index has %d members, want %d", got, want)
		}
	}
	legacy := func(t *testing.T, account uuid.UUID, size int) []domain.Session {
		t.Helper()
		// Simulate records created before this limit was deployed.
		oldRepo := NewRedisSessions(client, 100, 4)
		sessions := make([]domain.Session, size)
		for i := range sessions {
			sessions[i] = newSession(account, i)
			requireError(t, oldRepo.Create(ctx, sessions[i]), nil)
		}
		return sessions
	}
	t.Run("eleventh evicts oldest even after refresh", func(t *testing.T) {
		account := uuid.New()
		oldest := newSession(account, 0)
		requireError(t, repo.Create(ctx, oldest), nil)
		for i := 1; i < 10; i++ {
			requireError(t, repo.Create(ctx, newSession(account, i)), nil)
		}
		count(t, account, 10)
		requireError(t, repo.Rotate(ctx, usecase.SessionRotation{
			SessionID: oldest.ID, AccountID: account, AuthVersion: 1, CurrentHash: oldest.RefreshTokenHash,
			NewHash: domain.Secret(strings.Repeat("b", 64)), CSRFToken: oldest.CSRFToken, RefreshedAt: now,
			ExpiresAt: now.Add(2 * time.Hour),
		}), nil)
		invalid := newSession(account, 10)
		invalid.ExpiresAt = now.Add(-time.Millisecond)
		requireError(t, repo.Create(ctx, invalid), domain.ErrSessionExpired)
		_, err := repo.GetByID(ctx, oldest.ID)
		requireError(t, err, nil)
		requireError(t, repo.Create(ctx, newSession(account, 10)), nil)
		_, err = repo.GetByID(ctx, oldest.ID)
		requireError(t, err, domain.ErrSessionNotFound)
		count(t, account, 10)
		ttl, err := client.PExpireTime(ctx, sessionIndexKey(account)).Result()
		requireError(t, err, nil)
		if ttl.Milliseconds() != now.Add(time.Hour).UnixMilli() {
			t.Fatal("wrong index TTL after eviction")
		}
	})
	t.Run("concurrent limit and expired scores", func(t *testing.T) {
		account := uuid.New()
		index := sessionIndexKey(account)
		for range 4 {
			requireError(t, client.ZAdd(ctx, index, redis.Z{Score: float64(now.UnixMilli() - 1), Member: uuid.NewString()}).Err(), nil)
		}
		start, results := make(chan struct{}), make(chan error, 20)
		for i := range 20 {
			go func() { <-start; results <- repo.Create(ctx, newSession(account, i)) }()
		}
		close(start)
		for range 20 {
			requireError(t, <-results, nil)
		}
		count(t, account, 10)
		ids, err := client.ZRange(ctx, index, 0, 9).Result()
		requireError(t, err, nil)
		for _, id := range ids {
			_, err := repo.GetByID(ctx, uuid.MustParse(id))
			requireError(t, err, nil)
		}
	})
	t.Run("legacy admission and bounded cleanup", func(t *testing.T) {
		account := uuid.New()
		old := legacy(t, account, 13)
		requireError(t, repo.Create(ctx, newSession(account, 15)), nil)
		count(t, account, 10)
		for _, s := range old[:4] {
			_, err := repo.GetByID(ctx, s.ID)
			requireError(t, err, domain.ErrSessionNotFound)
		}

		account = uuid.New()
		old = legacy(t, account, 40)
		other := newSession(uuid.New(), 0)
		requireError(t, repo.Create(ctx, other), nil)
		requireError(t, repo.Create(ctx, newSession(account, 50)), usecase.ErrDependencyUnavailable)
		count(t, account, 40)
		for _, s := range old {
			_, err := repo.GetByID(ctx, s.ID)
			requireError(t, err, nil)
		}
		canceled, stop := context.WithCancel(ctx)
		stop()
		requireError(t, repo.RevokeAll(canceled, account, 1), context.Canceled)
		count(t, account, 40)
		requireError(t, repo.RevokeAll(ctx, account, 1), nil)
		count(t, account, 36)
		requireError(t, repo.RevokeAll(ctx, account, 1), nil)
		count(t, account, 32)
		live := 0
		for _, s := range old {
			if _, err := repo.GetByID(ctx, s.ID); err == nil {
				live++
			} else {
				requireError(t, err, domain.ErrSessionNotFound)
			}
		}
		if live != 32 {
			t.Fatalf("session hashes remaining = %d, want 32", live)
		}
		_, err := repo.GetByID(ctx, other.ID)
		requireError(t, err, nil)
		closed := redis.NewClient(client.Options())
		requireError(t, closed.Close(), nil)
		unavailable := NewRedisSessions(closed, 10, 4)
		requireError(t, unavailable.RevokeAll(ctx, account, 1), usecase.ErrDependencyUnavailable)
		requireError(t, unavailable.Create(ctx, newSession(account, 50)), usecase.ErrDependencyUnavailable)
	})
	t.Run("default batch on a thousand legacy members", func(t *testing.T) {
		account := uuid.New()
		normal := NewRedisSessions(client, 10, 100)
		newer := newSession(account, 0)
		newer.AuthVersion = 3
		newer.ExpiresAt = now.Add(time.Minute)
		requireError(t, normal.Create(ctx, newer), nil)
		index := sessionIndexKey(account)
		pipe := client.Pipeline()
		expires := now.Add(time.Hour)
		ids := make([]uuid.UUID, 1000)
		for i := range ids {
			ids[i] = uuid.New()
			key := sessionKey(ids[i])
			pipe.HSet(ctx, key, "account_id", account.String(), "auth_version", "1")
			pipe.PExpireAt(ctx, key, expires)
			pipe.ZAdd(ctx, index, redis.Z{Score: float64(expires.UnixMilli()), Member: ids[i].String()})
		}
		pipe.PExpireAt(ctx, index, expires)
		_, err := pipe.Exec(ctx)
		requireError(t, err, nil)
		requireError(t, normal.RevokeAll(ctx, account, 2), nil)
		count(t, account, 902)
		requireError(t, normal.RevokeAll(ctx, account, 2), nil)
		count(t, account, 803)
		stillPresent := client.Pipeline()
		keys := make([]*redis.IntCmd, 0, len(ids))
		for _, id := range ids {
			keys = append(keys, stillPresent.Exists(ctx, sessionKey(id)))
		}
		_, err = stillPresent.Exec(ctx)
		requireError(t, err, nil)
		var hashes int64
		for _, key := range keys {
			hashes += key.Val()
		}
		if hashes != 802 {
			t.Fatalf("old hashes remaining = %d, want 802", hashes)
		}
		_, err = normal.GetByID(ctx, newer.ID)
		requireError(t, err, nil)
	})

}
