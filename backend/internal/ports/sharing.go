package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/sharing"
)

// ShareLinkRepo persists hashed share links.
type ShareLinkRepo interface {
	Create(ctx context.Context, link sharing.ShareLink, tokenHash string) (sharing.ShareLink, error)
	// GetByHash resolves a token hash to the link (ErrNotFound when unknown).
	GetByHash(ctx context.Context, tokenHash string) (sharing.ShareLink, error)
	// GetByID resolves a link by id for authorization checks (ErrNotFound).
	GetByID(ctx context.Context, id string) (sharing.ShareLink, error)
	// ListByDashboard returns active links for the management UI.
	ListByDashboard(ctx context.Context, dashboardID string) ([]sharing.ShareLink, error)
	// Revoke marks a link revoked (idempotent).
	Revoke(ctx context.Context, id string) error
	// PublicDashboard resolves the dashboard id a token may view.
	DashboardForToken(ctx context.Context, tokenHash string) (sharing.ShareLink, error)
}
