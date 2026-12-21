package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/ports"
)

// ChartRepo implements ports.ChartRepo.
type ChartRepo struct {
	q *Queries
}

var _ ports.ChartRepo = (*ChartRepo)(nil)

// NewChartRepo exposes the chart repository.
func NewChartRepo(db DBTX) *ChartRepo {
	return &ChartRepo{q: New(db)}
}

func chartToDomain(r Chart) charts.Chart {
	return charts.Chart{
		ID:           r.ID.String(),
		OwnerID:      r.OwnerID.String(),
		Name:         r.Name,
		DataSourceID: r.DataSourceID.String(),
		VizType:      charts.VizType(r.VizType),
		Visibility:   charts.Visibility(r.Visibility),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
}

func chartUUID(id string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, ports.ErrNotFound
	}
	return parsed, nil
}

// Create stores a new chart.
func (r *ChartRepo) Create(ctx context.Context, c charts.Chart, querySpec []byte, vizConfig []byte) (charts.Chart, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return charts.Chart{}, err
	}
	owner, err := chartUUID(c.OwnerID)
	if err != nil {
		return charts.Chart{}, err
	}
	ds, err := chartUUID(c.DataSourceID)
	if err != nil {
		return charts.Chart{}, err
	}
	row, err := r.q.CreateChart(ctx, CreateChartParams{
		ID: id, OwnerID: owner, Name: c.Name, DataSourceID: ds,
		QuerySpec: querySpec, VizType: string(c.VizType),
		VizConfig: vizConfig, Visibility: string(c.Visibility),
	})
	if err != nil {
		return charts.Chart{}, err
	}
	return chartToDomain(row), nil
}

// GetByID loads a chart with its spec/config payloads.
func (r *ChartRepo) GetByID(ctx context.Context, id string) (charts.Chart, []byte, []byte, error) {
	parsed, err := chartUUID(id)
	if err != nil {
		return charts.Chart{}, nil, nil, ports.ErrNotFound
	}
	row, err := r.q.GetChart(ctx, parsed)
	if err != nil {
		return charts.Chart{}, nil, nil, mapNotFound(err)
	}
	return chartToDomain(row), row.QuerySpec, row.VizConfig, nil
}

// ListVisible returns charts owned by the user or workspace-visible.
func (r *ChartRepo) ListVisible(ctx context.Context, userID string, limit, offset int) ([]charts.Chart, int64, error) {
	parsed, err := chartUUID(userID)
	if err != nil {
		return nil, 0, ports.ErrNotFound
	}
	rows, err := r.q.ListChartsVisible(ctx, ListChartsVisibleParams{
		OwnerID: parsed, Limit: int32(limit), Offset: int32(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := r.q.CountChartsVisible(ctx, parsed)
	if err != nil {
		return nil, 0, err
	}
	out := make([]charts.Chart, 0, len(rows))
	for _, row := range rows {
		out = append(out, chartToDomain(row))
	}
	return out, total, nil
}

// Update applies a partial chart update (SELECT-merge, plain SET).
// querySpec/vizConfig are nil = keep existing.
func (r *ChartRepo) Update(ctx context.Context, id string, patch charts.Patch, querySpec []byte, vizConfig []byte) (charts.Chart, error) {
	parsed, err := chartUUID(id)
	if err != nil {
		return charts.Chart{}, ports.ErrNotFound
	}
	current, err := r.q.GetChart(ctx, parsed)
	if err != nil {
		return charts.Chart{}, mapNotFound(err)
	}
	cur := chartToDomain(current)

	name := cur.Name
	if patch.Name != nil {
		name = *patch.Name
	}
	viz := cur.VizType
	if patch.VizType != nil {
		viz = *patch.VizType
	}
	visibility := cur.Visibility
	if patch.Visibility != nil {
		visibility = *patch.Visibility
	}
	if querySpec == nil {
		querySpec = current.QuerySpec
	}
	if vizConfig == nil {
		vizConfig = current.VizConfig
	}

	row, err := r.q.UpdateChart(ctx, UpdateChartParams{
		ID: parsed, Name: name, QuerySpec: querySpec,
		VizType: string(viz), VizConfig: vizConfig, Visibility: string(visibility),
	})
	if err != nil {
		return charts.Chart{}, mapNotFound(err)
	}
	return chartToDomain(row), nil
}

// Delete removes a chart.
func (r *ChartRepo) Delete(ctx context.Context, id string) error {
	parsed, err := chartUUID(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteChart(ctx, parsed)
}
