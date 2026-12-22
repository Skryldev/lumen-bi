package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/savedview"
)

// SavedViewRepo stores saved views (V2 §10.10). Visibility-aware listing
// returns the actor's own rows plus workspace-visible ones; authorization
// per record happens in the service through the shared content rules.
type SavedViewRepo interface {
	Create(ctx context.Context, view savedview.SavedView) (savedview.SavedView, error)
	Get(ctx context.Context, id string) (savedview.SavedView, error)
	// ListVisible returns own + workspace-visible views, newest first.
	ListVisible(ctx context.Context, actorID string, limit, offset int) ([]savedview.SavedView, int, error)
	// Update stores the content fields and bumps the record's version.
	Update(ctx context.Context, view savedview.SavedView) (savedview.SavedView, error)
	Delete(ctx context.Context, id string) error
}
