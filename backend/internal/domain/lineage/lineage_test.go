package lineage

import (
	"fmt"
	"testing"

	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/domain/dashboard"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

const ds = "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5b"

func shopSet() ([]semantic.Model, []semantic.Dimension, []semantic.Measure, []semantic.Join) {
	models := []semantic.Model{
		{ID: "m-orders", Name: "orders", TableSchema: "public", TableName: "orders"},
		{ID: "m-customers", Name: "customers", TableSchema: "public", TableName: "customers"},
	}
	dimensions := []semantic.Dimension{
		{ID: "d-status", ModelID: "m-orders", Name: "status", Type: semantic.FieldString, Column: "status"},
		{ID: "d-country", ModelID: "m-customers", Name: "country", Type: semantic.FieldString, Column: "country"},
	}
	measures := []semantic.Measure{
		{ID: "ms-revenue", ModelID: "m-orders", Name: "revenue", Agg: semantic.AggSum, Column: "total_cents"},
		{ID: "ms-count", ModelID: "m-orders", Name: "row_count", Agg: semantic.AggCount},
	}
	joins := []semantic.Join{{ID: "j-1", ModelID: "m-orders", ToModelID: "m-customers", Type: "left", Cardinality: "many_to_one", FromColumn: "customer_id", ToColumn: "id"}}
	return models, dimensions, measures, joins
}

func TestKeysAreStableAndParseable(t *testing.T) {
	if TableKey(ds, "public", "orders") != ds+":table:public.orders" {
		t.Fatalf("table key: %s", TableKey(ds, "public", "orders"))
	}
	if ColumnKey(ds, "public", "orders", "status") != ds+":column:public.orders.status" {
		t.Fatalf("column key: %s", ColumnKey(ds, "public", "orders", "status"))
	}
	if DataSourceKey(ds) != ds+":data_source" {
		t.Fatalf("data source key: %s", DataSourceKey(ds))
	}
	if EntityKey(KindChart, "c-1") != "c-1:chart" {
		t.Fatalf("entity key: %s", EntityKey(KindChart, "c-1"))
	}
	kind, id, ok := ParseKey("c-1:chart")
	if !ok || kind != KindChart || id != "c-1" {
		t.Fatalf("parse: %v %v %v", kind, id, ok)
	}
	if _, _, ok := ParseKey(ds + ":table:public.orders"); ok {
		t.Fatal("a physical key is not an entity key")
	}
}

func TestFromSemanticBuildsTheFullChain(t *testing.T) {
	models, dims, measures, joins := shopSet()
	g := FromSemantic(ds, models, dims, measures, joins, "Shop")
	keys := make(map[string]Node)
	for _, n := range g.Nodes {
		keys[n.Key] = n
	}
	want := []string{
		DataSourceKey(ds),
		TableKey(ds, "public", "orders"), TableKey(ds, "public", "customers"),
		ColumnKey(ds, "public", "orders", "status"), ColumnKey(ds, "public", "orders", "total_cents"),
		ColumnKey(ds, "public", "customers", "country"),
		EntityKey(KindSemanticModel, "m-orders"), EntityKey(KindSemanticModel, "m-customers"),
		EntityKey(KindDimension, "d-status"), EntityKey(KindDimension, "d-country"),
		EntityKey(KindMeasure, "ms-revenue"), EntityKey(KindMeasure, "ms-count"),
	}
	for _, key := range want {
		if _, ok := keys[key]; !ok {
			t.Errorf("missing node %s", key)
		}
	}
	// The dedupe pass must have sorted and removed duplicates.
	for i := 1; i < len(g.Nodes); i++ {
		if g.Nodes[i-1].Key >= g.Nodes[i].Key {
			t.Fatalf("nodes are not sorted/deduplicated at %d: %s >= %s", i, g.Nodes[i-1].Key, g.Nodes[i].Key)
		}
	}
	// Chains: measure → model → table → data source, measure → column → table.
	edges := map[string]string{}
	for _, e := range g.Edges {
		edges[e.From+"\x00"+e.Kind] = e.To
	}
	rev := map[string]string{}
	for _, e := range g.Edges {
		rev[e.To+"\x00"+e.Kind] = e.From
	}
	if got := edges[EntityKey(KindMeasure, "ms-revenue")+"\x00"+Uses]; got != EntityKey(KindSemanticModel, "m-orders") {
		t.Errorf("measure → model: %s", got)
	}
	if got := edges[EntityKey(KindMeasure, "ms-revenue")+"\x00"+Uses]; got == "" {
		t.Error("measure has no uses edge")
	}
	if got := edges[EntityKey(KindSemanticModel, "m-orders")+"\x00"+Uses]; got != TableKey(ds, "public", "orders") {
		t.Errorf("model → table: %s", got)
	}
	if got := edges[TableKey(ds, "public", "orders")+"\x00"+Uses]; got != DataSourceKey(ds) {
		t.Errorf("table → data source: %s", got)
	}
	if got := rev[EntityKey(KindSemanticModel, "m-customers")+"\x00"+Joins]; got != EntityKey(KindSemanticModel, "m-orders") {
		t.Errorf("the relationship is recorded as joins: %s", got)
	}
	// Two measures over the same model: exactly one model→table edge.
	count := 0
	for _, e := range g.Edges {
		if e.From == EntityKey(KindSemanticModel, "m-orders") && e.To == TableKey(ds, "public", "orders") && e.Kind == Uses {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("model → table edge appears %d times", count)
	}
}

func TestFromChartResolvesFieldsAndBaseModel(t *testing.T) {
	models, dims, measures, _ := shopSet()
	chart := charts.Chart{ID: "c-1", Name: "Revenue by country", DataSourceID: ds}
	spec := querying.Spec{Model: "orders", Measures: []string{"revenue"}, Dimensions: []querying.DimensionSpec{{Name: "customers.country"}}, Filters: []querying.FilterSpec{{Field: "orders.status", Op: querying.OpEq, Value: "paid"}}}
	g := FromChart(chart, spec, models, dims, measures)

	hasEdge := func(from, to string) bool {
		for _, e := range g.Edges {
			if e.From == from && e.To == to {
				return true
			}
		}
		return false
	}
	chartKey := EntityKey(KindChart, "c-1")
	for _, to := range []string{
		EntityKey(KindMeasure, "ms-revenue"),
		EntityKey(KindDimension, "d-country"),
		EntityKey(KindDimension, "d-status"),
		EntityKey(KindSemanticModel, "m-orders"), // the base model, explicitly
		DataSourceKey(ds),
	} {
		if !hasEdge(chartKey, to) {
			t.Errorf("missing chart edge to %s", to)
		}
	}
	if hasEdge(chartKey, EntityKey(KindMeasure, "ms-count")) {
		t.Error("an unused measure must not be referenced")
	}
	// Unknown fields are silently skipped — the spec was validated at save
	// time, so this only happens if the layer changed underneath.
	unknown := FromChart(chart, querying.Spec{Model: "ghost", Measures: []string{"nope"}}, models, dims, measures)
	if len(unknown.Edges) != 1 || unknown.Edges[0].To != DataSourceKey(ds) {
		t.Fatalf("an unknown model contributes only the data source edge: %+v", unknown.Edges)
	}
}

func TestFromDashboardDeduplicatesCards(t *testing.T) {
	d := dashboard.Dashboard{ID: "dash-1", Name: "Board", OwnerID: "u-1"}
	cards := []dashboard.Card{
		{ID: "card-1", Kind: "chart", ChartID: "c-1"},
		{ID: "card-2", Kind: "chart", ChartID: "c-1"}, // the same chart twice
		{ID: "card-3", Kind: "text", Text: "note"},
	}
	g := FromDashboard(d, cards)
	uses := 0
	for _, e := range g.Edges {
		if e.Kind == Uses {
			uses++
		}
	}
	if uses != 1 || len(g.Edges) != 1 {
		t.Fatalf("one chart card per chart: %+v", g.Edges)
	}
}

func TestTraverseUpstreamDownstreamAndImpact(t *testing.T) {
	models, dims, measures, _ := shopSet()
	sem := FromSemantic(ds, models, dims, measures, joins1(), "Shop")
	chart := charts.Chart{ID: "c-1", Name: "Revenue", DataSourceID: ds}
	spec := querying.Spec{Model: "orders", Measures: []string{"revenue"}, Dimensions: []querying.DimensionSpec{{Name: "orders.status"}}}
	cg := FromChart(chart, spec, models, dims, measures)
	dash := FromDashboard(dashboard.Dashboard{ID: "dash-1", Name: "Board"}, []dashboard.Card{{Kind: "chart", ChartID: "c-1"}})

	nodes := append(append(append([]Node{}, sem.Nodes...), cg.Nodes...), dash.Nodes...)
	edges := append(append(append([]Edge{}, sem.Edges...), cg.Edges...), dash.Edges...)

	// Upstream of the chart: everything it reads from, transitively.
	g := Traverse(EntityKey(KindChart, "c-1"), nodes, edges)
	kinds := map[Kind]int{}
	for _, n := range g.Upstream {
		kinds[n.Kind]++
	}
	if kinds[KindMeasure] != 1 || kinds[KindDimension] != 1 || kinds[KindSemanticModel] != 1 || kinds[KindTable] != 1 || kinds[KindDataSource] != 1 {
		t.Fatalf("chart upstream: %+v", g.Upstream)
	}
	// Downstream of the model: the chart and the dashboard.
	g = Traverse(EntityKey(KindSemanticModel, "m-orders"), nodes, edges)
	if len(g.Impact) != 2 {
		t.Fatalf("impact of the model: %+v", g.Impact)
	}
	if g.Impact[0].Kind != KindChart || g.Impact[1].Kind != KindDashboard {
		t.Fatalf("impact kinds (sorted): %s %s", g.Impact[0].Kind, g.Impact[1].Kind)
	}
	// A dimension reads from its model and its physical column; through them
	// it reaches the table and the data source.
	g = Traverse(EntityKey(KindDimension, "d-status"), nodes, edges)
	kinds = map[Kind]int{}
	for _, n := range g.Upstream {
		kinds[n.Kind]++
	}
	if kinds[KindColumn] != 1 || kinds[KindSemanticModel] != 1 || kinds[KindTable] != 1 || kinds[KindDataSource] != 1 || len(g.Upstream) != 4 {
		t.Fatalf("dimension upstream: %+v", g.Upstream)
	}
	// An entity nothing reads: empty downstream and impact.
	g = Traverse(EntityKey(KindDimension, "d-country"), nodes, edges)
	if len(g.Downstream) != 0 || len(g.Impact) != 0 {
		t.Fatalf("leaf downstream: %+v", g.Downstream)
	}
	// A key that is not in the graph: an empty neighbourhood, no panic.
	g = Traverse("nope:chart", nodes, edges)
	if g.Entity.Defined() || len(g.Upstream) != 0 || len(g.Downstream) != 0 {
		t.Fatalf("unknown key: %+v", g)
	}
}

func TestTraverseSurfacesMissingEndpoints(t *testing.T) {
	nodes := []Node{{Key: "a:chart", Kind: KindChart, Name: "A"}, {Key: "b:measure", Kind: KindMeasure, Name: "B"}}
	edges := []Edge{{From: "a:chart", To: "gone:measure"}} // the target is gone
	g := Traverse("a:chart", nodes, edges)
	if len(g.Missing) != 1 {
		t.Fatalf("a dangling edge must be surfaced: %+v", g.Missing)
	}
	if len(g.Upstream) != 0 {
		t.Fatalf("upstream of a chart with a dangling edge: %+v", g.Upstream)
	}
}

func joins1() []semantic.Join {
	return []semantic.Join{{ID: "j-1", ModelID: "m-orders", ToModelID: "m-customers", Type: "left", Cardinality: "many_to_one", FromColumn: "customer_id", ToColumn: "id"}}
}

func TestGraphScalesReasonably(t *testing.T) {
	// 200 models × 10 fields; traversal must stay fast and complete.
	var models []semantic.Model
	var dims []semantic.Dimension
	var measures []semantic.Measure
	for i := 0; i < 200; i++ {
		m := semantic.Model{ID: fmt.Sprintf("m-%d", i), Name: fmt.Sprintf("t%d", i), TableSchema: "public", TableName: fmt.Sprintf("t%d", i)}
		models = append(models, m)
		for j := 0; j < 10; j++ {
			dims = append(dims, semantic.Dimension{ID: fmt.Sprintf("d-%d-%d", i, j), ModelID: m.ID, Name: fmt.Sprintf("f%d", j), Type: semantic.FieldString, Column: fmt.Sprintf("c%d", j)})
			measures = append(measures, semantic.Measure{ID: fmt.Sprintf("ms-%d-%d", i, j), ModelID: m.ID, Name: fmt.Sprintf("a%d", j), Agg: semantic.AggSum, Column: fmt.Sprintf("c%d", j)})
		}
	}
	g := FromSemantic(ds, models, dims, measures, nil, "Big")
	if len(g.Nodes) != 200*(1+1+10+10+10)+1 {
		t.Fatalf("nodes: %d", len(g.Nodes))
	}
}
