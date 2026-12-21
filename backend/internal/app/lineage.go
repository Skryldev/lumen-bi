package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/domain/dashboard"
	"github.com/lumenbi/backend/internal/domain/lineage"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// LineageService maintains the dependency graph (ADR-0011) and answers the
// three questions the contract names: what does this read from (upstream),
// what reads this (downstream), and what breaks if I change it (impact).
//
// The graph is written when entities change — a publish replaces a data
// source's semantic graph, a saved chart or layout replaces its edges — so
// an answer always reflects the state at the last change. A failed sync is
// logged and skipped, never fatal: the user action succeeded, the next
// change re-syncs, and the explorer surfaces a stale graph through its
// Missing list rather than pretending the graph is complete.
type LineageService struct {
	repo ports.LineageRepo
	data ports.DataSourceRepo
	sem  *SemanticService
	log  *slog.Logger
}

// NewLineageService wires the service.
func NewLineageService(repo ports.LineageRepo, data ports.DataSourceRepo, sem *SemanticService, logger *slog.Logger) *LineageService {
	if logger == nil {
		logger = slog.Default()
	}
	return &LineageService{repo: repo, data: data, sem: sem, log: logger}
}

// SyncSemantic replaces a data source's semantic graph after a publish.
func (s *LineageService) SyncSemantic(ctx context.Context, dataSourceID string, published *PublishedSet, sourceName string) {
	g := lineage.FromSemantic(dataSourceID, published.Models, published.Dimensions, published.Measures, published.Joins, sourceName)
	if err := s.repo.ReplaceSemantic(ctx, g); err != nil {
		s.log.Error("lineage sync failed", "err", err, "data_source_id", dataSourceID, "semantic_version", published.Number)
	}
}

// SyncChart replaces a chart's edges after a save. The spec is parsed from
// the stored bytes; one that does not parse (it was validated at save time,
// so this is a defect) still gets its node and its data-source edge.
func (s *LineageService) SyncChart(ctx context.Context, chart charts.Chart, specJSON []byte, published *PublishedSet) {
	if published == nil {
		s.log.Error("lineage chart sync: no published layer", "chart_id", chart.ID, "data_source_id", chart.DataSourceID)
		return
	}
	spec, err := querying.ParseQuerySpec(specJSON)
	if err != nil {
		s.log.Error("a stored chart spec does not parse", "err", err, "chart_id", chart.ID)
		spec = querying.Spec{}
	}
	g := lineage.FromChart(chart, spec, published.Models, published.Dimensions, published.Measures)
	if err := s.repo.ReplaceChart(ctx, g); err != nil {
		s.log.Error("lineage sync failed", "err", err, "chart_id", chart.ID)
	}
}

// SyncDashboard replaces a dashboard's edges after a layout save. Chart
// nodes it references are inserted as placeholders when absent, so the
// edges exist even if a chart has not synced yet.
func (s *LineageService) SyncDashboard(ctx context.Context, d dashboard.Dashboard, cards []dashboard.Card) {
	if err := s.repo.ReplaceDashboard(ctx, lineage.FromDashboard(d, cards)); err != nil {
		s.log.Error("lineage sync failed", "err", err, "dashboard_id", d.ID)
	}
}

// RemoveChart forgets a deleted chart.
func (s *LineageService) RemoveChart(ctx context.Context, id string) {
	if err := s.repo.RemoveEntity(ctx, lineage.KindChart, id); err != nil {
		s.log.Error("lineage removal failed", "err", err, "chart_id", id)
	}
}

// RemoveDashboard forgets a deleted dashboard.
func (s *LineageService) RemoveDashboard(ctx context.Context, id string) {
	if err := s.repo.RemoveEntity(ctx, lineage.KindDashboard, id); err != nil {
		s.log.Error("lineage removal failed", "err", err, "dashboard_id", id)
	}
}

// Graph answers the three questions for one entity: what it reads from
// (upstream), what reads it (downstream), and the impact of changing it —
// the downstream restricted to metrics, charts and dashboards.
//
// Reading lineage is reading the data catalog: the same capability that
// lets a role see the semantic layer lets it see what depends on what.
// Node names only; no data.
func (s *LineageService) Graph(ctx context.Context, actor user.SafeUser, kindStr, id string) (*lineage.Graph, error) {
	kind := lineage.Kind(kindStr)
	switch kind {
	case lineage.KindSemanticModel, lineage.KindDimension, lineage.KindMeasure, lineage.KindMetric:
		if err := requireDecide(authz.ResourceSemantic, authz.ActionView, actor, authz.NotApplicable, "the published catalog is required"); err != nil {
			return nil, err
		}
	case lineage.KindChart:
		if err := requireDecide(authz.ResourceChart, authz.ActionView, actor, authz.OtherVisible, "view permission on charts is required"); err != nil {
			return nil, err
		}
	case lineage.KindDashboard:
		if err := requireDecide(authz.ResourceDashboard, authz.ActionView, actor, authz.OtherVisible, "view permission on dashboards is required"); err != nil {
			return nil, err
		}
	case lineage.KindDataSource, lineage.KindTable, lineage.KindColumn:
		if err := requireDecide(authz.ResourceDataSource, authz.ActionView, actor, authz.NotApplicable, "the data catalog is required"); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: unknown lineage kind %q", ErrValidation, kindStr)
	}
	if !querying.ValidUUID(id) {
		return nil, fmt.Errorf("%w: %q is not an entity id", ErrValidation, id)
	}
	nodes, edges, err := s.repo.All(ctx)
	if err != nil {
		return nil, err
	}
	g := lineage.Traverse(lineage.EntityKey(kind, id), nodes, edges)
	if !g.Entity.Defined() {
		return nil, ports.ErrNotFound
	}
	return &g, nil
}

// IsWired reports whether the repository is present; hooks skip their sync
// otherwise (a deployment without lineage still works).
func (s *LineageService) IsWired() bool { return s != nil && s.repo != nil }
