package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/metrics"
)

// MetricRepo stores the governed metric registry (ADR-0009). Metrics are
// admin-authored business calculations; only published ones are queryable.
type MetricRepo interface {
	Create(ctx context.Context, m metrics.Metric) (metrics.Metric, error)
	Get(ctx context.Context, id string) (metrics.Metric, error)
	// List returns every metric of a data source, drafts included.
	List(ctx context.Context, dataSourceID string) ([]metrics.Metric, error)
	// ListPublished returns the metrics a spec may reference, by name.
	ListPublished(ctx context.Context, dataSourceID string) ([]metrics.Metric, error)
	Update(ctx context.Context, m metrics.Metric) (metrics.Metric, error)
	Delete(ctx context.Context, id string) error
	// ReplaceDependencies persists the metric-to-metric reference edges
	// (references to semantic measures are resolved at query time).
	ReplaceDependencies(ctx context.Context, metricID string, dependsOn []string) error
}
