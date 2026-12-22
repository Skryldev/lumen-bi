package ports

import (
	"context"
	"time"
)

// QueryHistoryEntry is one structured execution record (V2 §10.9): display
// metadata only — the spec hash, never filter values or credentials, so
// nothing sensitive can leak through the history view. user_id is nil when
// the account was deleted after the run; the denormalized email and data
// source name keep the record readable.
type QueryHistoryEntry struct {
	ID             string
	UserID         string // "" when the user was deleted
	UserEmail      string
	DataSourceID   string
	DataSourceName string
	ModelName      string
	SpecHash       string
	Status         string // ok | cache_hit | rejected:<code> | error
	DurationMS     int64
	Rows           int
	Cached         bool
	PolicyVersion  string
	CreatedAt      time.Time
}

// QueryHistoryFilter scopes a history listing.
type QueryHistoryFilter struct {
	// UserID restricts to one user; nil means every user (admins only).
	UserID *string
	// Status selects one status class; nil means any.
	Status *string
	Limit  int
	Offset int
}

// QueryHistoryPage is one page of history plus the total count for the
// filter (pagination must know the size without re-fetching).
type QueryHistoryPage struct {
	Items []QueryHistoryEntry
	Total int
}

// QueryHistoryRepo stores structured execution records.
type QueryHistoryRepo interface {
	Insert(ctx context.Context, entry QueryHistoryEntry) error
	List(ctx context.Context, filter QueryHistoryFilter) (QueryHistoryPage, error)
}
