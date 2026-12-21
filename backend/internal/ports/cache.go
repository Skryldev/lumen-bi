package ports

import (
	"context"
	"time"
)

// Cache is the query-result cache (Redis in production). Failures must never
// fail the request — callers fall back to direct execution.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	// DeletePrefix invalidates all keys with the prefix (semantic publish,
	// data-source edits).
	DeletePrefix(ctx context.Context, prefix string)
}
