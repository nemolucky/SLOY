package shared

import (
	"errors"
	"testing"

	client "github.com/nemolucky/SLOY/backend/pkg/redis"
	"github.com/redis/go-redis/v9"
)

func TestCloseBasketMutationClient(t *testing.T) {
	cfg := client.Config{Addr: "localhost:6379", Password: "test-password"}
	deps := Shared{Redis: client.New(cfg), BasketMutations: client.NewMutationClient(cfg)}
	read, write := deps.Redis.Options(), deps.BasketMutations.Options()
	if read.Addr != write.Addr || read.DB != write.DB || read.Password != write.Password ||
		read.MaxRetries != 3 || write.MaxRetries != 0 || write.MaxActiveConns != 4 {
		t.Fatal("unexpected Redis connection or retry configuration")
	}
	if err := deps.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(deps.BasketMutations.Ping(t.Context()).Err(), redis.ErrClosed) || !errors.Is(deps.Redis.Ping(t.Context()).Err(), redis.ErrClosed) {
		t.Fatal("Redis client remained available after shutdown")
	}
}
