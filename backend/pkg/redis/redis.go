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

// NewMutationClient creates a separate pool with command retries disabled.
func NewMutationClient(cfg Config) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:                  cfg.Addr,
		Password:              cfg.Password,
		MaxRetries:            -1,
		DialerRetries:         1,
		Protocol:              2,
		PoolSize:              4,
		MaxActiveConns:        4,
		ContextTimeoutEnabled: true,
	})
}
