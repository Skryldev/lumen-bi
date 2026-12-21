package ports

import (
	"context"
	"encoding/json"
)

// SettingsRepo stores the workspace settings as JSON documents, one per key.
type SettingsRepo interface {
	// Get returns the document stored for key, or ok=false when none is.
	Get(ctx context.Context, key string) (value json.RawMessage, ok bool, err error)
	// Put stores the document for key, replacing any previous value.
	Put(ctx context.Context, key string, value json.RawMessage) error
	// All returns every stored setting by key.
	All(ctx context.Context) (map[string]json.RawMessage, error)
}
