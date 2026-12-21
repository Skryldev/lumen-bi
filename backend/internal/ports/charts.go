package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/charts"
)

// ChartRepo persists saved charts.
type ChartRepo interface {
	Create(ctx context.Context, c charts.Chart, querySpec []byte, vizConfig []byte) (charts.Chart, error)
	GetByID(ctx context.Context, id string) (charts.Chart, []byte, []byte, error)
	ListVisible(ctx context.Context, userID string, limit, offset int) ([]charts.Chart, int64, error)
	Update(ctx context.Context, id string, patch charts.Patch, querySpec []byte, vizConfig []byte) (charts.Chart, error)
	Delete(ctx context.Context, id string) error
}
