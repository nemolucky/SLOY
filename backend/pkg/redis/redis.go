package redis

import "github.com/redis/go-redis/v9"

type Config struct {
	Addr     string
	Password string
}

func New(cfg Config) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:                  cfg.Addr,
		Password:              cfg.Password,
		ContextTimeoutEnabled: true,
	})
}
