package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SettingsRepo stores workspace settings in app_settings (sqlc queries).
type SettingsRepo struct {
	q *Queries
}

// NewSettingsRepo wires the repository.
func NewSettingsRepo(db DBTX) *SettingsRepo {
	return &SettingsRepo{q: New(db)}
}

// Get returns the document stored for key, or ok=false when none is.
func (r *SettingsRepo) Get(ctx context.Context, key string) (json.RawMessage, bool, error) {
	row, err := r.q.GetSetting(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(row.Value), true, nil
}

// Put stores the document for key, replacing any previous value.
func (r *SettingsRepo) Put(ctx context.Context, key string, value json.RawMessage) error {
	return r.q.UpsertSetting(ctx, UpsertSettingParams{Key: key, Value: value})
}

// All returns every stored setting by key.
func (r *SettingsRepo) All(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := r.q.ListSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(rows))
	for _, row := range rows {
		out[row.Key] = json.RawMessage(row.Value)
	}
	return out, nil
}
