// Package redis provides the go-redis client and the rate limiter used for
// login throttling. Cache adapters for query results arrive in Phase 5.
package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// NewClient builds a go-redis client.
func NewClient(addr, password string) (*goredis.Client, error) {
	client := goredis.NewClient(&goredis.Options{
		Addr:         addr,
		Password:     password,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		PoolSize:     20,
	})
	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping %s: %w", addr, err)
	}
	return client, nil
}

// RateLimiter implements ports.RateLimiter with a fixed-window INCR/EXPIRE
// counter. Budget is shared across all API replicas through Redis.
type RateLimiter struct {
	client *goredis.Client
}

// NewRateLimiter wraps a Redis client for shared rate-limit budgets.
func NewRateLimiter(client *goredis.Client) *RateLimiter {
	return &RateLimiter{client: client}
}

// fixedWindowScript counts one hit and arms the window's expiry only on the
// first hit. The window is therefore FIXED: it ends `window` after the
// first attempt, no matter how many attempts follow. Re-arming the expiry on
// every hit would let anyone who knows a victim's email keep that account
// locked out indefinitely just by retrying.
var fixedWindowScript = goredis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return count
`)

// Allow counts one hit for key within window. Denied hits still consume the
// counter (prevents bypass via parallel misses) but never extend the window.
// When denied it returns the time left until the window ends.
func (r *RateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	redisKey := "ratelimit:" + key
	seconds := int64(window / time.Second)
	if seconds < 1 {
		// A sub-second window is rounded up: EXPIRE 0 would delete the key
		// and silently disable the limit.
		seconds = 1
	}
	count, err := fixedWindowScript.Run(ctx, r.client, []string{redisKey}, seconds).Int64()
	if err != nil {
		return false, 0, fmt.Errorf("ratelimit incr: %w", err)
	}
	if count > int64(limit) {
		ttl, err := r.client.TTL(ctx, redisKey).Result()
		if err != nil || ttl < 0 {
			ttl = window
		}
		return false, ttl, nil
	}
	return true, 0, nil
}

// Probe adapts the client to the transport layer's Pinger for the readiness
// report: the cache is reported there but never gates readiness.
type Probe struct{ client *goredis.Client }

// NewProbe wires the readiness ping over one client.
func NewProbe(client *goredis.Client) *Probe { return &Probe{client: client} }

// Ping reports whether Redis answers.
func (p *Probe) Ping(ctx context.Context) error { return p.client.Ping(ctx).Err() }
