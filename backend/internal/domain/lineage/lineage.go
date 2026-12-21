// Package lineage is the maintained dependency graph (ADR-0011): who uses
// what, across physical tables and columns, semantic models and fields,
// metrics, charts and dashboards. Nodes and edges are written when entities
// are created, changed or published — never inferred from stored JSON after
// the fact — so impact analysis reads a graph that was complete at the
// moment of the change.
//
// An edge means "uses": From depends on To. Upstream of an entity is what
// it reads from; downstream is what reads it. A semantic relationship
// ("joins") is recorded too but is not a data dependency and is not
// followed.
package lineage

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/domain/dashboard"
	"github.com/lumenbi/backend/internal/domain/metrics"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

// Kind of a node.
type Kind string

// Node kinds, in dependency order (a chart sits atop a model, a model atop
// a table).
const (
	KindDataSource    Kind = "data_source"
	KindTable         Kind = "table"
	KindColumn        Kind = "column"
	KindSemanticModel Kind = "semantic_model"
	KindDimension     Kind = "dimension"
	KindMeasure       Kind = "measure"
	KindMetric        Kind = "metric"
	KindChart         Kind = "chart"
	KindDashboard     Kind = "dashboard"
)

// Edge kinds.
const (
	// Uses is the data-dependency edge kind.
	Uses = "uses"
	// Joins records a semantic relationship; it is shown but not followed.
	Joins = "joins"
)

// Node is one entity in the graph.
type Node struct {
	Key string `json:"key"`
	// Kind is one of the Kind constants.
	Kind         Kind   `json:"kind"`
	Name         string `json:"name"`
	DataSourceID string `json:"data_source_id,omitempty"`
	Metadata     Meta   `json:"metadata,omitempty"`
}

// Defined reports whether the node exists in the graph.
func (n Node) Defined() bool { return n.Key != "" }

// Meta carries the few facts the explorer shows without another lookup.
type Meta map[string]any

// Edge is one relationship in the graph.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// ---- stable keys ---------------------------------------------------------------

// TableKey is the node key of a physical table.
func TableKey(dataSourceID, schema, table string) string {
	return fmt.Sprintf("%s:table:%s.%s", dataSourceID, schema, table)
}

// ColumnKey is the node key of a physical column.
func ColumnKey(dataSourceID, schema, table, column string) string {
	return fmt.Sprintf("%s:column:%s.%s.%s", dataSourceID, schema, table, column)
}

// DataSourceKey is the node key of a data source.
func DataSourceKey(dataSourceID string) string { return dataSourceID + ":data_source" }

// EntityKey is the node key of an entity identified by its own id (semantic
// model, dimension, measure, metric, chart, dashboard).
func EntityKey(kind Kind, id string) string { return id + ":" + string(kind) }

// ParseKey splits an entity node key into its id and kind. Physical keys
// (table/column) carry their data source prefix and are not entity keys.
func ParseKey(key string) (Kind, string, bool) {
	i := strings.LastIndex(key, ":")
	if i < 0 {
		return "", "", false
	}
	kind := Kind(key[i+1:])
	switch kind {
	case KindSemanticModel, KindDimension, KindMeasure, KindMetric, KindChart, KindDashboard:
		return kind, key[:i], true
	}
	return "", "", false
}

// ---- what one write contributes ------------------------------------------------

// SemanticGraph is what one published semantic version contributes. It
// replaces the data source's previous semantic graph in one write.
type SemanticGraph struct {
	DataSourceID string
	Nodes        []Node
	Edges        []Edge
}

// ChartGraph is what one saved chart contributes.
type ChartGraph struct {
	ChartID string
	Nodes   []Node
	Edges   []Edge
}

// DashboardGraph is what one saved layout contributes.
type DashboardGraph struct {
	DashboardID string
	Nodes       []Node
	Edges       []Edge
}

// FromSemantic builds the graph of a published layer: data source → tables →
// models → fields → columns, plus a joins edge per relationship. The parts
// of the published set are passed individually — the set type belongs to the
// application layer; the domain receives domain types only.
func FromSemantic(dataSourceID string, models []semantic.Model, dimensions []semantic.Dimension, measures []semantic.Measure, joins []semantic.Join, sourceName string) SemanticGraph {
	g := SemanticGraph{DataSourceID: dataSourceID}
	dsKey := DataSourceKey(dataSourceID)
	g.Nodes = append(g.Nodes, Node{Key: dsKey, Kind: KindDataSource, Name: sourceName})
	modelNames := make(map[string]string, len(models))
	for _, m := range models {
		modelNames[m.ID] = m.Name
	}
	for _, m := range models {
		modelKey := EntityKey(KindSemanticModel, m.ID)
		tableKey := TableKey(dataSourceID, m.TableSchema, m.TableName)
		g.Nodes = append(g.Nodes,
			Node{Key: modelKey, Kind: KindSemanticModel, Name: m.Name, DataSourceID: dataSourceID, Metadata: Meta{"table": m.TableSchema + "." + m.TableName}},
			Node{Key: tableKey, Kind: KindTable, Name: m.TableSchema + "." + m.TableName, DataSourceID: dataSourceID},
		)
		g.Edges = append(g.Edges,
			Edge{From: modelKey, To: tableKey},
			Edge{From: tableKey, To: dsKey},
		)
		columns := make(map[string]string) // column → node key
		columnNode := func(column string) string {
			if key, ok := columns[column]; ok {
				return key
			}
			key := ColumnKey(dataSourceID, m.TableSchema, m.TableName, column)
			columns[column] = key
			g.Nodes = append(g.Nodes, Node{Key: key, Kind: KindColumn, Name: m.TableSchema + "." + m.TableName + "." + column, DataSourceID: dataSourceID})
			g.Edges = append(g.Edges, Edge{From: key, To: tableKey})
			return key
		}
		for _, d := range dimensions {
			if d.ModelID != m.ID {
				continue
			}
			dimKey := EntityKey(KindDimension, d.ID)
			g.Nodes = append(g.Nodes, Node{Key: dimKey, Kind: KindDimension, Name: m.Name + "." + d.Name, DataSourceID: dataSourceID, Metadata: Meta{"type": string(d.Type), "column": d.Column}})
			g.Edges = append(g.Edges, Edge{From: dimKey, To: modelKey})
			if d.Column != "" {
				g.Edges = append(g.Edges, Edge{From: dimKey, To: columnNode(d.Column)})
			}
		}
		for _, measure := range measures {
			if measure.ModelID != m.ID {
				continue
			}
			measureKey := EntityKey(KindMeasure, measure.ID)
			g.Nodes = append(g.Nodes, Node{Key: measureKey, Kind: KindMeasure, Name: m.Name + "." + measure.Name, DataSourceID: dataSourceID, Metadata: Meta{"agg": string(measure.Agg), "column": measure.Column, "derived": measure.Derived}})
			g.Edges = append(g.Edges, Edge{From: measureKey, To: modelKey})
			if measure.Column != "" {
				g.Edges = append(g.Edges, Edge{From: measureKey, To: columnNode(measure.Column)})
			}
		}
	}
	for _, j := range joins {
		from, to := EntityKey(KindSemanticModel, j.ModelID), EntityKey(KindSemanticModel, j.ToModelID)
		if containsNode(g.Nodes, from) && containsNode(g.Nodes, to) {
			g.Edges = append(g.Edges, Edge{From: from, To: to, Kind: Joins})
		}
	}
	dedupe(&g.Nodes, &g.Edges)
	return g
}

// FromChart builds the graph of a chart: chart → data source, chart → every
// field the spec names (resolved against the published layer's field ids),
// and chart → the spec's base model, so impact on a model lists the charts
// that use it even when they select none of its fields directly.
func FromChart(chart charts.Chart, spec querying.Spec, models []semantic.Model, dimensions []semantic.Dimension, measures []semantic.Measure) ChartGraph {
	g := ChartGraph{ChartID: chart.ID}
	chartKey := EntityKey(KindChart, chart.ID)
	g.Nodes = append(g.Nodes, Node{Key: chartKey, Kind: KindChart, Name: chart.Name, DataSourceID: chart.DataSourceID})
	g.Edges = append(g.Edges, Edge{From: chartKey, To: DataSourceKey(chart.DataSourceID)})
	modelByID := make(map[string]semantic.Model, len(models))
	modelByName := make(map[string]semantic.Model, len(models))
	for _, m := range models {
		modelByID[m.ID] = m
		modelByName[m.Name] = m
	}
	// "model.name" → field id, so a chart's edges survive renames of the
	// model: they point at the field, not at the string.
	dimensionIDs := make(map[string]string)
	measureIDs := make(map[string]string)
	for _, d := range dimensions {
		if m, ok := modelByID[d.ModelID]; ok {
			dimensionIDs[m.Name+"."+d.Name] = d.ID
		}
	}
	for _, m := range measures {
		if model, ok := modelByID[m.ModelID]; ok {
			measureIDs[model.Name+"."+m.Name] = m.ID
		}
	}
	used := make(map[string]bool)
	// A spec may reference a field bare when it is unambiguous on the base
	// model; resolve that the way the planner does.
	addField := func(ref string, kind Kind, ids map[string]string) {
		if used[ref] {
			return
		}
		used[ref] = true
		id, ok := ids[ref]
		if !ok && !strings.Contains(ref, ".") {
			id, ok = ids[spec.Model+"."+ref]
		}
		if ok {
			key := EntityKey(kind, id)
			if !containsNode(g.Nodes, key) {
				g.Nodes = append(g.Nodes, Node{Key: key, Kind: kind, Name: ref, DataSourceID: chart.DataSourceID})
			}
			g.Edges = append(g.Edges, Edge{From: chartKey, To: key})
		}
	}
	for _, name := range spec.Measures {
		addField(name, KindMeasure, measureIDs)
	}
	for _, d := range spec.Dimensions {
		addField(d.Name, KindDimension, dimensionIDs)
	}
	for _, f := range spec.Filters {
		addField(f.Field, KindDimension, dimensionIDs)
	}
	base := spec.Model
	if _, rest, found := strings.Cut(spec.Model, "."); found {
		base = strings.TrimSuffix(spec.Model, "."+rest)
	}
	if m, ok := modelByName[base]; ok {
		modelKey := EntityKey(KindSemanticModel, m.ID)
		if !containsNode(g.Nodes, modelKey) {
			g.Nodes = append(g.Nodes, Node{Key: modelKey, Kind: KindSemanticModel, Name: m.Name, DataSourceID: chart.DataSourceID})
		}
		g.Edges = append(g.Edges, Edge{From: chartKey, To: modelKey})
	}
	dedupe(&g.Nodes, &g.Edges)
	return g
}

// MetricGraph is what one saved metric contributes.
type MetricGraph struct {
	MetricID string
	Nodes    []Node
	Edges    []Edge
}

// FromMetric builds the graph of a metric: metric → its model, metric → the
// metrics its formula references, and metric → the semantic measures it
// reads (ids resolved by the caller against the published layer).
func FromMetric(m metrics.Metric, refMetricIDs []string, refMeasureIDs []string) MetricGraph {
	g := MetricGraph{MetricID: m.ID}
	key := EntityKey(KindMetric, m.ID)
	g.Nodes = append(g.Nodes, Node{Key: key, Kind: KindMetric, Name: m.Name, DataSourceID: m.DataSourceID, Metadata: Meta{"formula": m.Formula}})
	for _, modelID := range []string{m.ModelID} {
		g.Edges = append(g.Edges, Edge{From: key, To: EntityKey(KindSemanticModel, modelID)})
	}
	for _, id := range refMetricIDs {
		g.Nodes = append(g.Nodes, Node{Key: EntityKey(KindMetric, id), Kind: KindMetric, Name: "", Metadata: Meta{"placeholder": true}})
		g.Edges = append(g.Edges, Edge{From: key, To: EntityKey(KindMetric, id)})
	}
	for _, id := range refMeasureIDs {
		g.Nodes = append(g.Nodes, Node{Key: EntityKey(KindMeasure, id), Kind: KindMeasure, Name: "", Metadata: Meta{"placeholder": true}})
		g.Edges = append(g.Edges, Edge{From: key, To: EntityKey(KindMeasure, id)})
	}
	dedupe(&g.Nodes, &g.Edges)
	return g
}

// FromDashboard builds the graph of a saved layout: dashboard → its charts,
// one edge per chart card. A chart's node is created by the chart's own
// sync; the edge may reference a key whose node arrives shortly after.
func FromDashboard(d dashboard.Dashboard, cards []dashboard.Card) DashboardGraph {
	g := DashboardGraph{DashboardID: d.ID}
	dashKey := EntityKey(KindDashboard, d.ID)
	g.Nodes = append(g.Nodes, Node{Key: dashKey, Kind: KindDashboard, Name: d.Name})
	seen := make(map[string]bool)
	for _, card := range cards {
		if card.Kind != "chart" || card.ChartID == "" || seen[card.ChartID] {
			continue
		}
		seen[card.ChartID] = true
		g.Nodes = append(g.Nodes, Node{Key: EntityKey(KindChart, card.ChartID), Kind: KindChart, Name: "", Metadata: Meta{"placeholder": true}})
		g.Edges = append(g.Edges, Edge{From: dashKey, To: EntityKey(KindChart, card.ChartID)})
	}
	dedupe(&g.Nodes, &g.Edges)
	return g
}

func containsNode(nodes []Node, key string) bool {
	for _, n := range nodes {
		if n.Key == key {
			return true
		}
	}
	return false
}

func dedupe(nodes *[]Node, edges *[]Edge) {
	seenNodes := make(map[string]bool)
	outNodes := make([]Node, 0, len(*nodes))
	for _, n := range *nodes {
		if !seenNodes[n.Key] {
			seenNodes[n.Key] = true
			outNodes = append(outNodes, n)
		}
	}
	sort.Slice(outNodes, func(i, j int) bool { return outNodes[i].Key < outNodes[j].Key })
	seenEdges := make(map[string]bool)
	outEdges := make([]Edge, 0, len(*edges))
	for _, e := range *edges {
		if e.Kind == "" {
			e.Kind = Uses
		}
		id := e.From + "\x00" + e.To + "\x00" + e.Kind
		if !seenEdges[id] {
			seenEdges[id] = true
			outEdges = append(outEdges, e)
		}
	}
	sort.Slice(outEdges, func(i, j int) bool {
		return outEdges[i].From < outEdges[j].From || (outEdges[i].From == outEdges[j].From && outEdges[i].To < outEdges[j].To) ||
			(outEdges[i].From == outEdges[j].From && outEdges[i].To == outEdges[j].To && outEdges[i].Kind < outEdges[j].Kind)
	})
	*nodes = outNodes
	*edges = outEdges
}

// ---- reads ---------------------------------------------------------------------

// Graph is one entity's neighbourhood plus the impact of changing it.
type Graph struct {
	Entity     Node   `json:"entity"`
	Upstream   []Node `json:"upstream"`
	Downstream []Node `json:"downstream"`
	// Impact is the downstream restricted to the consumer kinds (metrics,
	// charts, dashboards): the answer to "what breaks if I change this?".
	Impact []Node `json:"impact"`
	// Missing lists edges whose endpoint node is gone — a defect of the
	// writers, surfaced rather than hidden.
	Missing []Edge `json:"missing,omitempty"`
}

// Traverse walks the edges from key: upstream follows "uses" backwards,
// downstream forwards. "joins" edges are shown by the explorer but not
// followed: two models joined through a relationship do not depend on each
// other's data.
func Traverse(key string, nodes []Node, edges []Edge) Graph {
	g := Graph{}
	byKey := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		byKey[n.Key] = n
	}
	g.Entity = byKey[key]
	back := make(map[string][]string)
	fwd := make(map[string][]string)
	for _, e := range edges {
		if e.Kind == Joins {
			continue
		}
		back[e.To] = append(back[e.To], e.From)
		fwd[e.From] = append(fwd[e.From], e.To)
		if !byKey[e.From].Defined() || !byKey[e.To].Defined() {
			g.Missing = append(g.Missing, e)
		}
	}
	collect := func(start string, index map[string][]string) []Node {
		seen := map[string]bool{start: true}
		var out []Node
		stack := []string{start}
		for len(stack) > 0 {
			current := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, next := range index[current] {
				if seen[next] {
					continue
				}
				seen[next] = true
				if n, ok := byKey[next]; ok {
					out = append(out, n)
				}
				stack = append(stack, next)
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Kind != out[j].Kind {
				return out[i].Kind < out[j].Kind
			}
			return out[i].Key < out[j].Key
		})
		return out
	}
	g.Upstream = collect(key, fwd)
	g.Downstream = collect(key, back)
	for _, n := range g.Downstream {
		switch n.Kind {
		case KindMetric, KindChart, KindDashboard:
			g.Impact = append(g.Impact, n)
		}
	}
	return g
}
