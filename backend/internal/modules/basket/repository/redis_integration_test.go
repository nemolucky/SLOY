package repository_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"maps"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	client "github.com/nemolucky/SLOY/backend/pkg/redis"
	"github.com/redis/go-redis/v9"
)

func redisFixture(t *testing.T) (*redis.Client, *repository.Redis) {
	t.Helper()
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	read := testutil.DisposableRedis(t, ctx)
	write := client.NewMutationClient(client.Config{Addr: read.Options().Addr})
	t.Cleanup(func() { _ = write.Close() })
	return read, newRepository(t, read, write, time.Second)
}

func newRepository(t *testing.T, read, write *redis.Client, timeout time.Duration) *repository.Redis {
	t.Helper()
	repo, err := repository.NewRedis(read, write, timeout)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func keyFor(t *testing.T, account uuid.UUID) string {
	t.Helper()
	key, err := repository.BasketKey(account)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func expectError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func expectMutation(t *testing.T, result domain.Mutation, err error, changed bool, revision *uuid.UUID, total int) {
	t.Helper()
	if err != nil || result.Changed != changed || !reflect.DeepEqual(result.Basket.Revision, revision) || result.Basket.TotalQuantity() != total {
		t.Fatalf("mutation = %+v, %v, want changed=%v revision=%v total=%d", result, err, changed, revision, total)
	}
}

func expectStored(t *testing.T, read *redis.Client, key string, revision *uuid.UUID, quantities map[uuid.UUID]int) {
	t.Helper()
	fields, err := read.HGetAll(t.Context(), key).Result()
	expectError(t, err, nil)
	want := make(map[string]string)
	if revision != nil {
		want["_revision"] = revision.String()
	}
	for id, qty := range quantities {
		want[id.String()] = fmt.Sprint(qty)
	}
	if !maps.Equal(fields, want) {
		t.Fatalf("stored hash = %v, want %v", fields, want)
	}
}

func TestRedisLifecycle(t *testing.T) {
	read, repo := redisFixture(t)
	ctx := t.Context()
	account, x, y := uuid.New(), uuid.New(), uuid.New()
	key := keyFor(t, account)
	basket, err := repo.Get(ctx, account)
	expectError(t, err, nil)
	if basket.Revision != nil || len(basket.Items) != 0 {
		t.Fatal("missing basket was not empty")
	}

	a, b, c, d, e := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	result, err := repo.Add(ctx, account, nil, a, x, 1)
	expectMutation(t, result, err, true, &a, 1)
	expectStored(t, read, key, &a, map[uuid.UUID]int{x: 1})
	result, err = repo.Add(ctx, account, &a, b, x, 1)
	expectMutation(t, result, err, true, &b, 2)
	result, err = repo.Add(ctx, account, &b, c, y, 1)
	expectMutation(t, result, err, true, &c, 3)
	result, err = repo.SetQuantity(ctx, account, &c, d, x, 3)
	expectMutation(t, result, err, true, &d, 4)
	expectStored(t, read, key, &d, map[uuid.UUID]int{x: 3, y: 1})
	result, err = repo.SetQuantity(ctx, account, &d, e, x, 3)
	expectMutation(t, result, err, false, &d, 4)
	_, err = repo.SetQuantity(ctx, account, &d, e, uuid.New(), 1)
	expectError(t, err, domain.ErrItemNotFound)
	result, err = repo.Remove(ctx, account, &d, e, uuid.New())
	expectMutation(t, result, err, false, &d, 4)
	result, err = repo.Remove(ctx, account, &d, e, x)
	expectMutation(t, result, err, true, &e, 1)
	expectStored(t, read, key, &e, map[uuid.UUID]int{y: 1})
	result, err = repo.Remove(ctx, account, &e, uuid.New(), y)
	expectMutation(t, result, err, true, nil, 0)
	expectStored(t, read, key, nil, nil)
	result, err = repo.Clear(ctx, account, nil)
	expectMutation(t, result, err, false, nil, 0)

	a = uuid.New()
	_, err = repo.Add(ctx, account, nil, a, x, 1)
	expectError(t, err, nil)
	cleanup, err := repo.ClearIfRevision(ctx, account, uuid.New())
	expectError(t, err, nil)
	if cleanup != domain.RevisionMismatch {
		t.Fatal(cleanup)
	}
	expectStored(t, read, key, &a, map[uuid.UUID]int{x: 1})
	cleanup, err = repo.ClearIfRevision(ctx, account, a)
	expectError(t, err, nil)
	if cleanup != domain.Cleared {
		t.Fatal(cleanup)
	}
	cleanup, err = repo.ClearIfRevision(ctx, account, a)
	expectError(t, err, nil)
	if cleanup != domain.AlreadyEmpty {
		t.Fatal(cleanup)
	}
	expectStored(t, read, key, nil, nil)
	b = uuid.New()
	_, err = repo.Add(ctx, account, nil, b, x, 1)
	expectError(t, err, nil)
	result, err = repo.Clear(ctx, account, &b)
	expectMutation(t, result, err, true, nil, 0)
	expectStored(t, read, key, nil, nil)
	expectError(t, read.Set(ctx, key, "corrupt", time.Hour).Err(), nil)
	expectError(t, repo.Delete(ctx, account), nil)
	expectError(t, repo.Delete(ctx, account), nil)
	expectStored(t, read, key, nil, nil)
}

func TestRedisBoundariesAndTTL(t *testing.T) {
	read, repo := redisFixture(t)
	ctx := t.Context()
	account, x, y := uuid.New(), uuid.New(), uuid.New()
	key := keyFor(t, account)
	a, b := uuid.New(), uuid.New()
	_, err := repo.Add(ctx, account, nil, a, x, 1)
	expectError(t, err, nil)
	fullTTL := func() {
		t.Helper()
		ttl, err := read.PTTL(ctx, key).Result()
		if err != nil || ttl > repository.BasketTTL || ttl < repository.BasketTTL-time.Minute {
			t.Fatalf("fresh TTL = %v, %v", ttl, err)
		}
	}
	fullTTL()
	shorten := func() {
		t.Helper()
		expectError(t, read.PExpire(ctx, key, time.Minute).Err(), nil)
	}
	shorten()
	for _, tt := range []struct {
		name string
		call func() error
		want error
	}{
		{"get", func() error { _, err := repo.Get(ctx, account); return err }, nil},
		{"no-op", func() error { _, err := repo.SetQuantity(ctx, account, &a, b, x, 1); return err }, nil},
		{"conflict before no-op", func() error { _, err := repo.SetQuantity(ctx, account, nil, b, x, 1); return err }, domain.ErrRevisionConflict},
		{"zero", func() error { _, err := repo.Add(ctx, account, &a, b, x, 0); return err }, domain.ErrInvalidQuantity},
		{"100", func() error { _, err := repo.Add(ctx, account, &a, b, x, 100); return err }, domain.ErrInvalidQuantity},
		{"overflow", func() error { _, err := repo.Add(ctx, account, &a, b, x, 99); return err }, domain.ErrQuantityLimit},
		{"nil account", func() error { _, err := repo.Add(ctx, uuid.Nil, &a, b, x, 1); return err }, domain.ErrInvalidArguments},
		{"nil product", func() error { _, err := repo.Add(ctx, account, &a, b, uuid.Nil, 1); return err }, domain.ErrInvalidProductID},
		{"nil expected", func() error { nilID := uuid.Nil; _, err := repo.Add(ctx, account, &nilID, b, x, 1); return err }, domain.ErrInvalidArguments},
		{"nil candidate", func() error { _, err := repo.Add(ctx, account, &a, uuid.Nil, x, 1); return err }, domain.ErrInvalidArguments},
		{"same candidate", func() error { _, err := repo.Add(ctx, account, &a, a, x, 1); return err }, domain.ErrInvalidArguments},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expectError(t, tt.call(), tt.want)
			expectStored(t, read, key, &a, map[uuid.UUID]int{x: 1})
			ttl, err := read.PTTL(ctx, key).Result()
			if err != nil || ttl <= 0 || ttl > time.Minute {
				t.Fatalf("TTL after %s = %v, %v", tt.name, ttl, err)
			}
		})
	}
	_, err = repo.Add(ctx, account, &a, b, y, 1)
	expectError(t, err, nil)
	fullTTL()
	shorten()
	a = uuid.New()
	_, err = repo.SetQuantity(ctx, account, &b, a, x, 99)
	expectError(t, err, nil)
	fullTTL()
	shorten()
	b = uuid.New()
	_, err = repo.Remove(ctx, account, &a, b, y)
	expectError(t, err, nil)
	fullTTL()
	expectError(t, read.PExpireAt(ctx, key, time.Now().Add(-time.Second)).Err(), nil)
	basket, err := repo.Get(ctx, account)
	expectError(t, err, nil)
	if basket.Revision != nil || len(basket.Items) != 0 {
		t.Fatal("expired basket returned data")
	}
	c := uuid.New()
	result, err := repo.Add(ctx, account, nil, c, x, 99)
	expectMutation(t, result, err, true, &c, 99)
	for i := 1; i < domain.MaxProducts; i++ {
		next := uuid.New()
		result, err = repo.Add(ctx, account, &c, next, uuid.New(), 99)
		expectMutation(t, result, err, true, &next, (i+1)*99)
		c = next
	}
	before, err := read.HGetAll(ctx, key).Result()
	expectError(t, err, nil)
	shorten()
	_, err = repo.Add(ctx, account, &c, uuid.New(), y, 1)
	expectError(t, err, domain.ErrProductLimit)
	after, err := read.HGetAll(ctx, key).Result()
	expectError(t, err, nil)
	ttl, err := read.PTTL(ctx, key).Result()
	if !maps.Equal(before, after) || len(after) != 51 || ttl <= 0 || ttl > time.Minute || err != nil {
		t.Fatalf("product limit changed state or TTL: %d fields, %v, %v", len(after), ttl, err)
	}
}

func TestRedisCorruption(t *testing.T) {
	read, repo := redisFixture(t)
	ctx := t.Context()
	product, revision := uuid.New(), uuid.New()
	valid := map[string]string{"_revision": revision.String(), product.String(): "1"}
	over := maps.Clone(valid)
	for i := range 50 {
		over[(uuid.UUID{15: byte(i + 1)}).String()] = "1"
	}
	for name, fields := range map[string]map[string]string{
		"wrong type": nil, "no TTL": valid, "missing revision": {product.String(): "1"},
		"invalid revision":      {"_revision": "bad", product.String(): "1"},
		"nil revision":          {"_revision": uuid.Nil.String(), product.String(): "1"},
		"wrong product":         {"_revision": revision.String(), "_reserved": "1"},
		"noncanonical UUID":     {"_revision": revision.String(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA": "1"},
		"invalid quantity":      {"_revision": revision.String(), product.String(): "x"},
		"zero":                  {"_revision": revision.String(), product.String(): "0"},
		"100":                   {"_revision": revision.String(), product.String(): "100"},
		"noncanonical quantity": {"_revision": revision.String(), product.String(): "01"},
		"revision only":         {"_revision": revision.String()}, "oversized": over,
		"oversized revision": {"_revision": strings.Repeat("a", 256), product.String(): "1"},
		"oversized field":    {"_revision": revision.String(), strings.Repeat("a", 256): "1"},
		"oversized quantity": {"_revision": revision.String(), product.String(): strings.Repeat("9", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			account := uuid.New()
			key := keyFor(t, account)
			if fields == nil {
				expectError(t, read.Set(ctx, key, "string", time.Minute).Err(), nil)
			} else {
				expectError(t, read.HSet(ctx, key, fields).Err(), nil)
				if name != "no TTL" {
					expectError(t, read.PExpire(ctx, key, time.Minute).Err(), nil)
				}
			}
			before, err := read.Dump(ctx, key).Result()
			expectError(t, err, nil)
			_, err = repo.Get(ctx, account)
			expectError(t, err, domain.ErrCorruptedBasket)
			_, err = repo.Add(ctx, account, &revision, uuid.New(), product, 1)
			expectError(t, err, domain.ErrCorruptedBasket)
			_, err = repo.SetQuantity(ctx, account, &revision, uuid.New(), product, 2)
			expectError(t, err, domain.ErrCorruptedBasket)
			_, err = repo.Remove(ctx, account, &revision, uuid.New(), product)
			expectError(t, err, domain.ErrCorruptedBasket)
			_, err = repo.Clear(ctx, account, &revision)
			expectError(t, err, domain.ErrCorruptedBasket)
			_, err = repo.ClearIfRevision(ctx, account, revision)
			expectError(t, err, domain.ErrCorruptedBasket)
			after, err := read.Dump(ctx, key).Result()
			expectError(t, err, nil)
			ttl, err := read.PTTL(ctx, key).Result()
			expectError(t, err, nil)
			if after != before || (name == "no TTL" && ttl != -1) || (name != "no TTL" && (ttl <= 0 || ttl > time.Minute)) {
				t.Fatalf("corrupt state or TTL changed: %v", ttl)
			}
		})
	}
}

func TestRedisConcurrency(t *testing.T) {
	_, repo := redisFixture(t)
	ctx := t.Context()
	for _, pair := range [][2]string{{"add", "add"}, {"set", "set"}, {"add", "set"}, {"add", "other"}, {"remove", "set"}, {"clear", "add"}, {"cleanup", "add"}} {
		t.Run(pair[0]+"/"+pair[1], func(t *testing.T) {
			account, x, y, revision := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			_, err := repo.Add(ctx, account, nil, revision, x, 1)
			expectError(t, err, nil)
			start := make(chan struct{})
			results := make(chan error, 2)
			var readers sync.WaitGroup
			const reads = 6
			for range reads {
				readers.Go(func() {
					<-start
					basket, err := repo.Get(ctx, account)
					if err != nil {
						t.Errorf("concurrent get: %v", err)
					} else if err := basket.Validate(); err != nil {
						t.Errorf("invalid snapshot: %v", err)
					}
				})
			}
			run := func(op string) {
				<-start
				candidate := uuid.New()
				var err error
				switch op {
				case "add":
					_, err = repo.Add(ctx, account, &revision, candidate, x, 1)
				case "other":
					_, err = repo.Add(ctx, account, &revision, candidate, y, 1)
				case "set":
					_, err = repo.SetQuantity(ctx, account, &revision, candidate, x, 3)
				case "remove":
					_, err = repo.Remove(ctx, account, &revision, candidate, x)
				case "clear":
					_, err = repo.Clear(ctx, account, &revision)
				case "cleanup":
					var outcome domain.CleanupResult
					outcome, err = repo.ClearIfRevision(ctx, account, revision)
					if err == nil && outcome == domain.RevisionMismatch {
						err = domain.ErrRevisionConflict
					}
				}
				results <- err
			}
			go run(pair[0])
			go run(pair[1])
			close(start)
			first, second := <-results, <-results
			firstWon := first == nil && errors.Is(second, domain.ErrRevisionConflict)
			secondWon := second == nil && errors.Is(first, domain.ErrRevisionConflict)
			if !firstWon && !secondWon {
				t.Fatalf("race outcomes = %v, %v", first, second)
			}
			readers.Wait()
			final, err := repo.Get(ctx, account)
			expectError(t, err, nil)
			if final.Revision != nil && *final.Revision == revision {
				t.Fatal("winning mutation did not replace revision")
			}
			if final.Revision == nil {
				next := uuid.New()
				_, err := repo.Add(ctx, account, nil, next, y, 1)
				expectError(t, err, nil)
				outcome, err := repo.ClearIfRevision(ctx, account, revision)
				if err != nil || outcome != domain.RevisionMismatch {
					t.Fatalf("cleanup of replaced revision: %v %v", outcome, err)
				}
			}
		})
	}
}
