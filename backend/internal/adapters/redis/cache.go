package redis

import (
	"context"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/lumenbi/backend/internal/ports"
)

// Cache implements ports.Cache over go-redis.
type Cache struct {
	client *goredis.Client
	prefix string
}

// NewCache wraps the client; all keys get the namespace prefix.
func NewCache(client *goredis.Client) *Cache {
	return &Cache{client: client, prefix: "querycache:"}
}

func (c *Cache) fullKey(key string) string { return c.prefix + key }

// Get returns the cached bytes; misses return (nil, false).
func (c *Cache) Get(ctx context.Context, key string) ([]byte, bool) {
	val, err := c.client.Get(ctx, c.fullKey(key)).Bytes()
	if err != nil {
		return nil, false
	}
	return val, true
}

// Set stores the value with TTL; errors are swallowed (cache is best-effort).
func (c *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	_ = c.client.Set(ctx, c.fullKey(key), value, ttl).Err()
}

// DeletePrefix invalidates matching keys via SCAN batches (bounded).
func (c *Cache) DeletePrefix(ctx context.Context, prefix string) {
	pattern := c.fullKey(prefix) + "*"
	var cursor uint64
	for {
		keys, next, err := c.client.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			return // best-effort invalidation
		}
		if len(keys) > 0 {
			_ = c.client.Del(ctx, keys...).Err()
		}
		if next == 0 {
			return
		}
		cursor = next
	}
}

var _ ports.Cache = (*Cache)(nil)
