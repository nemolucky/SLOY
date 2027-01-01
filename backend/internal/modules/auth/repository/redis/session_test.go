package redis

import (
	"context"
	"errors"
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

func TestRedisSessionsIntegration(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := testutil.DisposableRedis(t, ctx)
	repo := NewRedisSessions(client, 10, 100)
	now, err := client.Time(ctx).Result()
	requireError(t, err, nil)
	now = now.UTC().Truncate(time.Millisecond)
	newSession := func(account uuid.UUID, expires time.Time) domain.Session {
		return domain.Session{AuthVersion: 9007199254740993, ID: uuid.New(), AccountID: account, RefreshTokenHash: domain.Secret(strings.Repeat("a", 64)),
			CSRFToken: "fixture-csrf", CreatedAt: now, LastRefreshedAt: now, ExpiresAt: expires}
	}
	rotation := func(s domain.Session) usecase.SessionRotation {
		return usecase.SessionRotation{AuthVersion: s.AuthVersion, SessionID: s.ID, AccountID: s.AccountID, CurrentHash: s.RefreshTokenHash,
			NewHash: domain.Secret(strings.Repeat("b", 64)), CSRFToken: s.CSRFToken, RefreshedAt: now.Add(time.Second),
			ExpiresAt: s.ExpiresAt.Add(time.Minute)}
	}
	expectExpiry := func(t *testing.T, key string, expires time.Time) {
		t.Helper()
		stored, err := client.PExpireTime(ctx, key).Result()
		requireError(t, err, nil)
		if stored.Milliseconds() != expires.UnixMilli() {
			t.Fatalf("unexpected Redis expiry: %d", stored.Milliseconds())
		}
	}
	t.Run("create read and TTL", func(t *testing.T) {
		account := uuid.New()
		short, long := newSession(account, now.Add(time.Minute)), newSession(account, now.Add(2*time.Minute))
		requireError(t, repo.Create(ctx, long), nil)
		requireError(t, client.ZAdd(ctx, sessionIndexKey(account), redis.Z{Score: float64(now.UnixMilli() - 1), Member: uuid.NewString()}).Err(), nil)
		requireError(t, repo.Create(ctx, short), nil)
		duplicate := short
		duplicate.CSRFToken = "different"
		requireError(t, repo.Create(ctx, duplicate), domain.ErrSessionAlreadyExists)
		expectExpiry(t, sessionKey(short.ID), short.ExpiresAt)
		got, err := repo.GetByID(ctx, short.ID)
		requireError(t, err, nil)
		if got == nil || *got != short {
			t.Fatal("stored session differs")
		}
		expectExpiry(t, sessionKey(short.ID), short.ExpiresAt)
		members, err := client.ZRange(ctx, sessionIndexKey(account), 0, -1).Result()
		requireError(t, err, nil)
		if len(members) != 2 || members[0] != short.ID.String() || members[1] != long.ID.String() {
			t.Fatal("incorrect index membership")
		}
		expectExpiry(t, sessionIndexKey(account), long.ExpiresAt)
		requireError(t, repo.Revoke(ctx, long.ID, account), nil)
		expectExpiry(t, sessionIndexKey(account), short.ExpiresAt)
		requireError(t, repo.Revoke(ctx, short.ID, account), nil)
		requireError(t, repo.Revoke(ctx, short.ID, account), nil)
		count, err := client.Exists(ctx, sessionIndexKey(account)).Result()
		requireError(t, err, nil)
		if count != 0 {
			t.Fatal("empty index survived")
		}
	})
	t.Run("rotation rejects a different or missing auth version", func(t *testing.T) {
		s := newSession(uuid.New(), now.Add(time.Minute))
		requireError(t, repo.Create(ctx, s), nil)
		change := rotation(s)
		change.AuthVersion--
		requireError(t, repo.Rotate(ctx, change), domain.ErrSessionNotFound)
		got, err := repo.GetByID(ctx, s.ID)
		requireError(t, err, nil)
		if *got != s {
			t.Fatal("rotation with a different version changed the session")
		}
		requireError(t, client.HDel(ctx, sessionKey(s.ID), "auth_version").Err(), nil)
		_, err = repo.GetByID(ctx, s.ID)
		requireError(t, err, domain.ErrSessionNotFound)
		requireError(t, repo.Rotate(ctx, rotation(s)), domain.ErrSessionNotFound)
		expectExpiry(t, sessionKey(s.ID), s.ExpiresAt)
	})
	t.Run("expiry and corrupt records", func(t *testing.T) {
		clock, err := client.Time(ctx).Result()
		requireError(t, err, nil)
		s := newSession(uuid.New(), clock.Add(250*time.Millisecond))
		requireError(t, repo.Create(ctx, s), nil)
		deadline := time.Now().Add(2 * time.Second)
		for {
			_, err := repo.GetByID(ctx, s.ID)
			if errors.Is(err, domain.ErrSessionNotFound) {
				break
			}
			if err != nil && !errors.Is(err, domain.ErrSessionExpired) {
				t.Fatal(err)
			}
			if time.Now().After(deadline) {
				t.Fatal("session did not expire")
			}
			time.Sleep(10 * time.Millisecond)
		}
		s = newSession(uuid.New(), now.Add(time.Minute))
		requireError(t, repo.Create(ctx, s), nil)
		requireError(t, client.HSet(ctx, sessionKey(s.ID), "expires_at", "invalid").Err(), nil)
		got, err := repo.GetByID(ctx, s.ID)
		if err == nil || got != nil {
			t.Fatal("corrupt session accepted")
		}
		if err := repo.Rotate(ctx, rotation(s)); err == nil {
			t.Fatal("corrupt session rotated")
		}
	})
	t.Run("rotation and checks", func(t *testing.T) {
		s := newSession(uuid.New(), now.Add(time.Minute))
		requireError(t, repo.Create(ctx, s), nil)
		change := rotation(s)
		wrong := change
		wrong.CurrentHash = domain.Secret(strings.Repeat("c", 64))
		wrong.CSRFToken = "wrong"
		requireError(t, repo.Rotate(ctx, wrong), domain.ErrInvalidCSRFToken)
		wrong.AccountID = uuid.New()
		requireError(t, repo.Rotate(ctx, wrong), domain.ErrSessionAccountMismatch)
		requireError(t, repo.Revoke(ctx, s.ID, wrong.AccountID), domain.ErrSessionAccountMismatch)
		expectExpiry(t, sessionKey(s.ID), s.ExpiresAt)
		requireError(t, repo.Rotate(ctx, change), nil)
		got, err := repo.GetByID(ctx, s.ID)
		requireError(t, err, nil)
		s.RefreshTokenHash = change.NewHash
		s.ExpiresAt = change.ExpiresAt
		s.LastRefreshedAt = change.RefreshedAt
		if got == nil || *got != s {
			t.Fatal("rotation changed incorrect fields")
		}
		score, err := client.ZScore(ctx, sessionIndexKey(s.AccountID), s.ID.String()).Result()
		requireError(t, err, nil)
		if score != float64(change.ExpiresAt.UnixMilli()) {
			t.Fatal("index expiry was not updated")
		}
		expectExpiry(t, sessionKey(s.ID), change.ExpiresAt)
		expectExpiry(t, sessionIndexKey(s.AccountID), change.ExpiresAt)
		requireError(t, repo.Rotate(ctx, change), domain.ErrRefreshTokenReused)
		_, err = repo.GetByID(ctx, s.ID)
		requireError(t, err, domain.ErrSessionNotFound)
	})
	t.Run("concurrent rotation", func(t *testing.T) {
		s := newSession(uuid.New(), now.Add(time.Minute))
		requireError(t, repo.Create(ctx, s), nil)
		change := rotation(s)
		start, results := make(chan struct{}), make(chan error, 2)
		for range 2 {
			go func() { <-start; results <- repo.Rotate(ctx, change) }()
		}
		close(start)
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		requireError(t, first, nil)
		requireError(t, second, domain.ErrRefreshTokenReused)
		_, err := repo.GetByID(ctx, s.ID)
		requireError(t, err, domain.ErrSessionNotFound)
	})
	t.Run("revoke all preserves newer generations", func(t *testing.T) {
		old := newSession(uuid.New(), now.Add(time.Minute))
		newer := newSession(old.AccountID, now.Add(2*time.Minute))
		newer.AuthVersion++
		requireError(t, repo.Create(ctx, old), nil)
		requireError(t, repo.Create(ctx, newer), nil)
		requireError(t, repo.RevokeAll(ctx, old.AccountID, old.AuthVersion), nil)
		_, err := repo.GetByID(ctx, old.ID)
		requireError(t, err, domain.ErrSessionNotFound)
		_, err = repo.GetByID(ctx, newer.ID)
		requireError(t, err, nil)
		expectExpiry(t, sessionIndexKey(old.AccountID), newer.ExpiresAt)
	})

	t.Run("revoke all races with rotation", func(t *testing.T) {
		account := uuid.New()
		a, b := newSession(account, now.Add(time.Minute)), newSession(account, now.Add(time.Minute))
		other := newSession(uuid.New(), now.Add(time.Minute))
		for _, s := range []domain.Session{a, b, other} {
			requireError(t, repo.Create(ctx, s), nil)
		}
		start := make(chan struct{})
		revoked, rotated := make(chan error, 1), make(chan error, 1)
		go func() { <-start; revoked <- repo.RevokeAll(ctx, account, a.AuthVersion) }()
		go func() { <-start; rotated <- repo.Rotate(ctx, rotation(a)) }()
		close(start)
		requireError(t, <-revoked, nil)
		if err := <-rotated; err != nil {
			requireError(t, err, domain.ErrSessionNotFound)
		}
		requireError(t, repo.RevokeAll(ctx, account, a.AuthVersion), nil)
		for _, s := range []domain.Session{a, b} {
			_, err := repo.GetByID(ctx, s.ID)
			requireError(t, err, domain.ErrSessionNotFound)
		}
		_, err := repo.GetByID(ctx, other.ID)
		requireError(t, err, nil)
		count, err := client.Exists(ctx, sessionIndexKey(account)).Result()
		requireError(t, err, nil)
		if count != 0 {
			t.Fatal("revoked account index survived")
		}
	})
}
