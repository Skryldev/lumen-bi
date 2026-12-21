package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/lineage"
)

// LineageRepo maintains the dependency graph (ADR-0011). Writes replace one
// entity's contribution in full — a graph that is only ever appended to
// would remember dependencies that no longer exist.
type LineageRepo interface {
	// ReplaceSemantic replaces a data source's semantic graph (models,
	// fields, their columns and tables) with the given one. Semantic nodes
	// the new version no longer has are tombstoned; their edges cascade.
	ReplaceSemantic(ctx context.Context, g lineage.SemanticGraph) error
	// ReplaceChart replaces one chart's edges; its node is upserted.
	ReplaceChart(ctx context.Context, g lineage.ChartGraph) error
	// ReplaceDashboard replaces one dashboard's edges. Chart nodes it
	// references are inserted as placeholders if absent, never overwriting
	// nodes the charts synced themselves.
	ReplaceDashboard(ctx context.Context, g lineage.DashboardGraph) error
	// ReplaceMetric replaces a metric's edges; its node is upserted.
	// Placeholder nodes for the metrics and measures it references are
	// inserted when absent.
	ReplaceMetric(ctx context.Context, g lineage.MetricGraph) error
	// RemoveEntity removes a chart's, dashboard's or metric's node and, with
	// it, its edges.
	RemoveEntity(ctx context.Context, kind lineage.Kind, id string) error
	// All returns the graph. It is a metadata-DB table of a size a workspace
	// serves in one read; if that stops being true, this becomes a recursive
	// CTE per neighbourhood.
	All(ctx context.Context) ([]lineage.Node, []lineage.Edge, error)
}
