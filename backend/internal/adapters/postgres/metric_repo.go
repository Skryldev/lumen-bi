package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/metrics"
	"github.com/lumenbi/backend/internal/ports"
)

// MetricRepo implements ports.MetricRepo over sqlc queries.
type MetricRepo struct {
	q *Queries
}

var _ ports.MetricRepo = (*MetricRepo)(nil)

// NewMetricRepo exposes the metric repository.
func NewMetricRepo(db DBTX) *MetricRepo {
	return &MetricRepo{q: New(db)}
}

func metricToDomain(r Metric) metrics.Metric {
	return metrics.Metric{
		ID:           r.ID.String(),
		DataSourceID: r.DataSourceID.String(),
		ModelID:      r.ModelID.String(),
		Name:         r.Name,
		LabelEn:      r.LabelEn,
		LabelFa:      r.LabelFa,
		Description:  r.Description,
		Formula:      r.Formula,
		Format:       metrics.Format(r.Format),
		Unit:         r.Unit,
		Decimals:     int(r.Decimals),
		Status:       metrics.Status(r.Status),
		Version:      int(r.Version),
		OwnerID:      r.OwnerID.String(),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
}

// Create stores a new metric as a draft.
func (r *MetricRepo) Create(ctx context.Context, m metrics.Metric) (metrics.Metric, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return metrics.Metric{}, err
	}
	ds, err := chartUUID(m.DataSourceID)
	if err != nil {
		return metrics.Metric{}, err
	}
	model, err := chartUUID(m.ModelID)
	if err != nil {
		return metrics.Metric{}, err
	}
	owner, err := chartUUID(m.OwnerID)
	if err != nil {
		return metrics.Metric{}, err
	}
	row, err := r.q.CreateMetric(ctx, CreateMetricParams{
		ID: id, DataSourceID: ds, ModelID: model, Name: m.Name,
		LabelEn: m.LabelEn, LabelFa: m.LabelFa, Description: m.Description,
		Formula: m.Formula, Format: string(m.Format), Unit: m.Unit,
		Decimals: int32(m.Decimals), Status: string(metrics.StatusDraft), Version: 1, OwnerID: owner,
	})
	if err != nil {
		return metrics.Metric{}, err
	}
	return metricToDomain(row), nil
}

// Get loads one metric.
func (r *MetricRepo) Get(ctx context.Context, id string) (metrics.Metric, error) {
	parsed, err := chartUUID(id)
	if err != nil {
		return metrics.Metric{}, ports.ErrNotFound
	}
	row, err := r.q.GetMetric(ctx, parsed)
	if err != nil {
		return metrics.Metric{}, mapNotFound(err)
	}
	return metricToDomain(row), nil
}

// List returns every metric of a data source, drafts included.
func (r *MetricRepo) List(ctx context.Context, dataSourceID string) ([]metrics.Metric, error) {
	ds, err := chartUUID(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListMetricsByDataSource(ctx, ds)
	if err != nil {
		return nil, err
	}
	out := make([]metrics.Metric, 0, len(rows))
	for _, row := range rows {
		out = append(out, metricToDomain(row))
	}
	return out, nil
}

// ListPublished returns the metrics a spec may reference.
func (r *MetricRepo) ListPublished(ctx context.Context, dataSourceID string) ([]metrics.Metric, error) {
	ds, err := chartUUID(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListPublishedMetrics(ctx, ds)
	if err != nil {
		return nil, err
	}
	out := make([]metrics.Metric, 0, len(rows))
	for _, row := range rows {
		out = append(out, metricToDomain(row))
	}
	return out, nil
}

// Update stores the new state (the service decides the version bump).
func (r *MetricRepo) Update(ctx context.Context, m metrics.Metric) (metrics.Metric, error) {
	parsed, err := chartUUID(m.ID)
	if err != nil {
		return metrics.Metric{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateMetric(ctx, UpdateMetricParams{
		ID: parsed, Name: m.Name, LabelEn: m.LabelEn, LabelFa: m.LabelFa,
		Description: m.Description, Formula: m.Formula, Format: string(m.Format),
		Unit: m.Unit, Decimals: int32(m.Decimals), Status: string(m.Status), Version: int32(m.Version),
	})
	if err != nil {
		return metrics.Metric{}, mapNotFound(err)
	}
	return metricToDomain(row), nil
}

// Delete removes a metric and its dependency edges.
func (r *MetricRepo) Delete(ctx context.Context, id string) error {
	parsed, err := chartUUID(id)
	if err != nil {
		return ports.ErrNotFound
	}
	if err := r.q.DeleteMetric(ctx, parsed); err != nil {
		return mapNotFound(err)
	}
	return nil
}

// ReplaceDependencies persists the metric-to-metric reference edges.
func (r *MetricRepo) ReplaceDependencies(ctx context.Context, metricID string, dependsOn []string) error {
	parsed, err := chartUUID(metricID)
	if err != nil {
		return ports.ErrNotFound
	}
	if err := r.q.ReplaceMetricDependencies(ctx, parsed); err != nil {
		return err
	}
	for _, dep := range dependsOn {
		depID, err := chartUUID(dep)
		if err != nil {
			continue // a reference to a semantic measure, not to a metric
		}
		if err := r.q.InsertMetricDependency(ctx, InsertMetricDependencyParams{MetricID: parsed, DependsOnID: depID}); err != nil {
			return err
		}
	}
	return nil
}
