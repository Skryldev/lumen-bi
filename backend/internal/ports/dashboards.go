package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/dashboard"
)

// DashboardRepo persists dashboards and their cards with ETag optimistic
// locking on layout updates.
type DashboardRepo interface {
	Create(ctx context.Context, d dashboard.Dashboard, layout, filtersJSON, settings []byte) (dashboard.Dashboard, error)
	GetByID(ctx context.Context, id string) (dashboard.Dashboard, []byte, []byte, []byte, error) // entity + layout + filters + settings
	ListVisible(ctx context.Context, userID string, limit, offset int) ([]dashboard.Dashboard, int64, error)
	UpdateMeta(ctx context.Context, id string, d dashboard.Dashboard) (dashboard.Dashboard, error)
	// UpdateLayout applies layout+filters+settings only when etag matches the
	// stored value (lost-update protection); returns ErrConflict on mismatch.
	UpdateLayout(ctx context.Context, id string, layout, filtersJSON, settings []byte, newETag, expectedETag string) (dashboard.Dashboard, error)
	Delete(ctx context.Context, id string) error

	ListCards(ctx context.Context, dashboardID string) ([]dashboard.Card, error)
	ReplaceCards(ctx context.Context, dashboardID string, cards []dashboard.Card) error
}
