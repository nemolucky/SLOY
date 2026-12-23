package shared

import (
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/nemolucky/SLOY/backend/pkg/redis"
	goredis "github.com/redis/go-redis/v9"
)

func newRedis(cfg config.RedisConfig) *goredis.Client {
	return redis.New(redis.Config{Addr: cfg.Addr, Password: cfg.Password})
}
