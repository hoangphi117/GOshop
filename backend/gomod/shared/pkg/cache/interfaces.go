package cache

import (
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisCacheService interface {
	Set(key string, value any, ttl time.Duration) error
	SetNX(key string, value any, ttl time.Duration) (bool, error)
	Get(key string, dest any) error
	Clear(pattern string) error
	Exists(key string) (bool, error)
	Del(key string) error
	Incr(key string) (int64, error)
	Expire(key string, ttl time.Duration) error
	TTL(key string) (time.Duration, error)
}

// BatchCache is an optional capability implemented by RedisCacheService backends
// that support multi-key round-trips (MGET / pipelined SET) to avoid N+1 loops.
type BatchCache interface {
	MGet(keys []string) (map[string][]byte, error)
	MSet(items map[string]any, ttl time.Duration) error
}

// RedisClientProvider is an optional capability exposing the underlying
// *redis.Client for atomic Lua scripts (e.g. distributed token bucket).
type RedisClientProvider interface {
	RedisClient() *redis.Client
}
