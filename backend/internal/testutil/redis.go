package testutil

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func DisposableRedis(t *testing.T, ctx context.Context) *redis.Client {
	t.Helper()
	client, _ := disposableRedis(t, ctx, false)
	return client
}

func DisposableRedisWithRestart(t *testing.T, ctx context.Context) (*redis.Client, func(context.Context)) {
	t.Helper()
	return disposableRedis(t, ctx, true)
}

func disposableRedis(t *testing.T, ctx context.Context, restartable bool) (*redis.Client, func(context.Context)) {
	t.Helper()
	docker := func(ctx context.Context, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	args := []string{"run", "--detach", "--rm", "--publish", "127.0.0.1::6379", "redis:7-alpine"}
	if restartable {
		// Keep the published socket address while restarting the Redis process.
		args = append(args, "sh", "-c", "while true; do redis-server --save '' --appendonly no; done")
	}
	id := docker(ctx, args...)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("remove Redis container: %v: %s", err, out)
		}
	})
	client := redis.NewClient(&redis.Options{Addr: docker(ctx, "port", id, "6379/tcp"), ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	wait := func(ctx context.Context) {
		for client.Ping(ctx).Err() != nil {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	wait(ctx)
	return client, func(ctx context.Context) {
		docker(ctx, "exec", id, "redis-cli", "SHUTDOWN", "NOSAVE")
		wait(ctx)
	}
}
