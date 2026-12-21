package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/lineage"
	"github.com/lumenbi/backend/internal/ports"
)

// LineageRepo implements ports.LineageRepo over sqlc queries.
type LineageRepo struct {
	q *Queries
}

var _ ports.LineageRepo = (*LineageRepo)(nil)

// NewLineageRepo exposes the lineage repository.
func NewLineageRepo(db DBTX) *LineageRepo {
	return &LineageRepo{q: New(db)}
}

// nodesJSON marshals nodes into the payload the upsert statements expand.
func nodesJSON(nodes []lineage.Node) ([]byte, error) {
	payload := make([]map[string]any, len(nodes))
	for i, n := range nodes {
		payload[i] = map[string]any{
			"key": n.Key, "kind": n.Kind, "name": n.Name,
			"data_source_id": n.DataSourceID, "metadata": n.Metadata,
		}
	}
	return json.Marshal(payload)
}

// edgesJSON marshals edges into the payload the edge upsert expands.
func edgesJSON(edges []lineage.Edge) ([]byte, error) {
	payload := make([]map[string]any, len(edges))
	for i, e := range edges {
		payload[i] = map[string]any{"from": e.From, "to": e.To, "kind": e.Kind}
	}
	return json.Marshal(payload)
}

// ReplaceSemantic implements the corresponding port method.
func (r *LineageRepo) ReplaceSemantic(ctx context.Context, g lineage.SemanticGraph) error {
	nodes, err := nodesJSON(g.Nodes)
	if err != nil {
		return err
	}
	edges, err := edgesJSON(g.Edges)
	if err != nil {
		return err
	}
	if err := r.q.UpsertLineageNodes(ctx, nodes); err != nil {
		return err
	}
	if err := r.q.UpsertLineageEdges(ctx, edges); err != nil {
		return err
	}
	keys := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		switch n.Kind {
		case lineage.KindSemanticModel, lineage.KindDimension, lineage.KindMeasure:
			keys = append(keys, n.Key)
		}
	}
	kept, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	dsID := pgtype.UUID{}
	for _, n := range g.Nodes {
		if n.DataSourceID != "" {
			if parsed, perr := uuid.Parse(n.DataSourceID); perr == nil {
				dsID = pgtype.UUID{Bytes: parsed, Valid: true}
			}
			break
		}
	}
	return r.q.DeleteLineageSemanticNodesNotIn(ctx, DeleteLineageSemanticNodesNotInParams{
		DataSourceID: dsID,
		KeptKeys:     kept,
	})
}

// ReplaceChart implements the corresponding port method.
func (r *LineageRepo) ReplaceChart(ctx context.Context, g lineage.ChartGraph) error {
	if err := r.q.DeleteLineageEdgesFrom(ctx, lineage.EntityKey(lineage.KindChart, g.ChartID)); err != nil {
		return err
	}
	nodes, err := nodesJSON(g.Nodes)
	if err != nil {
		return err
	}
	if err := r.q.UpsertLineageNodes(ctx, nodes); err != nil {
		return err
	}
	edges, err := edgesJSON(g.Edges)
	if err != nil {
		return err
	}
	return r.q.UpsertLineageEdges(ctx, edges)
}

// ReplaceDashboard implements the corresponding port method.
func (r *LineageRepo) ReplaceDashboard(ctx context.Context, g lineage.DashboardGraph) error {
	if err := r.q.DeleteLineageEdgesFrom(ctx, lineage.EntityKey(lineage.KindDashboard, g.DashboardID)); err != nil {
		return err
	}
	nodes, err := nodesJSON(g.Nodes)
	if err != nil {
		return err
	}
	if err := r.q.EnsureLineageNodes(ctx, nodes); err != nil {
		return err
	}
	edges, err := edgesJSON(g.Edges)
	if err != nil {
		return err
	}
	return r.q.UpsertLineageEdges(ctx, edges)
}

// ReplaceMetric implements the corresponding port method.
func (r *LineageRepo) ReplaceMetric(ctx context.Context, g lineage.MetricGraph) error {
	if err := r.q.DeleteLineageEdgesFrom(ctx, lineage.EntityKey(lineage.KindMetric, g.MetricID)); err != nil {
		return err
	}
	nodes, err := nodesJSON(g.Nodes)
	if err != nil {
		return err
	}
	if err := r.q.EnsureLineageNodes(ctx, nodes); err != nil {
		return err
	}
	edges, err := edgesJSON(g.Edges)
	if err != nil {
		return err
	}
	return r.q.UpsertLineageEdges(ctx, edges)
}

// RemoveEntity implements the corresponding port method.
func (r *LineageRepo) RemoveEntity(ctx context.Context, kind lineage.Kind, id string) error {
	return r.q.DeleteLineageNode(ctx, lineage.EntityKey(kind, id))
}

// All implements the corresponding port method.
func (r *LineageRepo) All(ctx context.Context) ([]lineage.Node, []lineage.Edge, error) {
	rows, err := r.q.ListLineageNodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]lineage.Node, 0, len(rows))
	for _, row := range rows {
		n := lineage.Node{
			Key: row.Key, Kind: lineage.Kind(row.Kind), Name: row.Name,
			DataSourceID: fromPgUUID(row.DataSourceID),
		}
		if len(row.Metadata) > 0 {
			_ = json.Unmarshal(row.Metadata, &n.Metadata)
		}
		nodes = append(nodes, n)
	}
	edgeRows, err := r.q.ListLineageEdges(ctx)
	if err != nil {
		return nil, nil, err
	}
	edges := make([]lineage.Edge, 0, len(edgeRows))
	for _, row := range edgeRows {
		edges = append(edges, lineage.Edge{From: row.FromKey, To: row.ToKey, Kind: row.Kind})
	}
	return nodes, edges, nil
}
