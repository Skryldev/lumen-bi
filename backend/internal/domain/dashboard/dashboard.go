// Package dashboard holds the dashboard aggregate: layout, cards, global
// filters, ETag-based optimistic locking on layout updates.
package dashboard

import (
	"time"
)

// Visibility mirrors chart visibility semantics.
type Visibility string

// Visibility levels (mirrors charts).
const (
	VisibilityPrivate   Visibility = "private"
	VisibilityWorkspace Visibility = "workspace"
)

// Card is one tile: a chart reference or a text/markdown tile.
type Card struct {
	ID          string         `json:"id"`
	DashboardID string         `json:"dashboard_id"`
	ChartID     string         `json:"chart_id"` // empty for text cards
	Kind        string         `json:"kind"`     // chart | text
	Position    map[string]any `json:"position"` // x,y,w,h (grid units)
	Overrides   map[string]any `json:"overrides"`
	Text        string         `json:"text,omitempty"`
}

// Dashboard is the aggregate root.
type Dashboard struct {
	ID           string     `json:"id"`
	OwnerID      string     `json:"owner_id"`
	Name         string     `json:"name"`
	Layout       []Card     `json:"-"`
	FiltersJSON  []byte     `json:"-"`
	SettingsJSON []byte     `json:"-"`
	Visibility   Visibility `json:"visibility"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	ETag         string     `json:"etag"`
}
