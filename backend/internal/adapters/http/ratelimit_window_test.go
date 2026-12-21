package http_test

// Rate-limiter window semantics (Redis, testcontainers). The login
// throttles are only correct if the window is fixed: it must end a fixed
// time after the FIRST attempt, and refused attempts must never extend it.

import (
	"context"
	"testing"
	"time"

	redisadapter "github.com/lumenbi/backend/internal/adapters/redis"
)

// TestRateLimitWindowIsFixed: a denied retry inside the window does not
// restart the window, so a lockout always ends on schedule. With a sliding
// window, anyone who knows a victim's email could keep that account locked
// out indefinitely just by retrying.
func TestRateLimitWindowIsFixed(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	limiter := redisadapter.NewRateLimiter(startRedis(t, ctx))
	const (
		key    = "test:fixed-window"
		limit  = 5
		window = 4 * time.Second
	)

	for i := 0; i < limit; i++ {
		allowed, _, err := limiter.Allow(ctx, key, limit, window)
		if err != nil || !allowed {
			t.Fatalf("hit %d inside the budget must be allowed (allowed=%v err=%v)", i+1, allowed, err)
		}
	}
	if allowed, retryAfter, err := limiter.Allow(ctx, key, limit, window); err != nil || allowed {
		t.Fatalf("the hit over the budget must be denied (allowed=%v err=%v)", allowed, err)
	} else if retryAfter <= 0 || retryAfter > window {
		t.Fatalf("retry-after must be inside the window, got %v", retryAfter)
	}

	// Retry one third into the window: still denied.
	time.Sleep(window / 3)
	if allowed, _, err := limiter.Allow(ctx, key, limit, window); err != nil || allowed {
		t.Fatalf("a retry inside the window must be denied (allowed=%v err=%v)", allowed, err)
	}

	// The original window ends at t = window. A sliding window re-armed by
	// the retry would end at t = window/3 + window instead. Probe at
	// t = window + window/6: strictly after the fixed end (with a third of
	// a window of margin) and strictly before the sliding end (same margin).
	time.Sleep(window - window/3 + window/6)
	allowed, _, err := limiter.Allow(ctx, key, limit, window)
	if err != nil || !allowed {
		t.Fatalf("the window must have ended one window after its first hit, despite the denied retry (allowed=%v err=%v)", allowed, err)
	}
}

// TestRateLimitKeysAreIndependent: budgets are per key, so exhausting one
// never affects another.
func TestRateLimitKeysAreIndependent(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	limiter := redisadapter.NewRateLimiter(startRedis(t, ctx))
	for i := 0; i < 3; i++ {
		if _, _, err := limiter.Allow(ctx, "test:exhausted", 2, time.Minute); err != nil {
			t.Fatalf("allow: %v", err)
		}
	}
	if allowed, _, _ := limiter.Allow(ctx, "test:exhausted", 2, time.Minute); allowed {
		t.Fatal("budget of 2 must be exhausted by the third hit")
	}
	if allowed, _, err := limiter.Allow(ctx, "test:other", 2, time.Minute); err != nil || !allowed {
		t.Fatalf("another key must have its own budget (allowed=%v err=%v)", allowed, err)
	}
}

// TestRateLimitSubSecondWindowStillLimits: a sub-second window must be
// rounded up, not turned into "no limit" (EXPIRE 0 deletes the key).
func TestRateLimitSubSecondWindowStillLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	limiter := redisadapter.NewRateLimiter(startRedis(t, ctx))
	allowed, _, err := limiter.Allow(ctx, "test:sub-second", 1, 100*time.Millisecond)
	if err != nil || !allowed {
		t.Fatalf("first hit must be allowed (allowed=%v err=%v)", allowed, err)
	}
	if allowed, _, err := limiter.Allow(ctx, "test:sub-second", 1, 100*time.Millisecond); err != nil || allowed {
		t.Fatalf("a sub-second window must still enforce its limit (allowed=%v err=%v)", allowed, err)
	}
}
