package querying

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// ---- fixtures ---------------------------------------------------------------

type fixture struct {
	models    []semantic.Model
	dims      []semantic.Dimension
	measures  []semantic.Measure
	joins     []semantic.Join
	nextModel int
	nextEdge  int
	nextField int
}

func newFixture() *fixture { return &fixture{} }

// model adds a model over table "t_<name>" in the public schema.
func (f *fixture) model(name string, fields map[string]semantic.FieldType) *fixture {
	f.nextModel++
	id := fmt.Sprintf("m-%s", name)
	f.models = append(f.models, semantic.Model{ID: id, Name: name, TableName: name})
	// Every model gets a row count so it can stand alone as a base.
	f.measures = append(f.measures, semantic.Measure{ID: "ms-" + name + "-row_count", ModelID: id, Name: "row_count", Agg: semantic.AggCount})
	for column, typ := range fields {
		f.nextField++
		f.dims = append(f.dims, semantic.Dimension{ID: fmt.Sprintf("d-%s-%s", name, column), ModelID: id, Name: column, Type: typ, Column: column})
	}
	return f
}

func (f *fixture) modelID(name string) string {
	for _, m := range f.models {
		if m.Name == name {
			return m.ID
		}
	}
	return ""
}

// sum adds a SUM measure over model.column.
func (f *fixture) sum(model, name, column string) *fixture {
	f.measures = append(f.measures, semantic.Measure{ID: "ms-" + model + "-" + name, ModelID: f.modelID(model), Name: name, Agg: semantic.AggSum, Column: column})
	return f
}

// distinct adds a COUNT(DISTINCT model.column) measure.
func (f *fixture) distinct(model, name, column string) *fixture {
	f.measures = append(f.measures, semantic.Measure{ID: "ms-" + model + "-" + name, ModelID: f.modelID(model), Name: name, Agg: semantic.AggCountDistinct, Column: column})
	return f
}

// derived adds a derived measure to a model.
func (f *fixture) derived(model, name, formula string) *fixture {
	f.measures = append(f.measures, semantic.Measure{ID: "ms-" + model + "-" + name, ModelID: f.modelID(model), Name: name, Derived: formula})
	return f
}

// join declares a relationship from → to.
func (f *fixture) join(from, to, cardinality, fromCol, toCol string) *fixture {
	f.nextEdge++
	f.joins = append(f.joins, semantic.Join{
		ID: fmt.Sprintf("j-%03d-%s-%s", f.nextEdge, from, to), ModelID: f.modelID(from), ToModelID: f.modelID(to),
		Type: "left", Cardinality: cardinality, FromColumn: fromCol, ToColumn: toCol,
	})
	return f
}

func (f *fixture) layer() SemanticLayer {
	return SemanticLayer{Version: 1, Models: f.models, Dimensions: f.dims, Measures: f.measures, Joins: f.joins}
}

var testAsOf = time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)

var testPrincipal = Principal{ID: "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5b", Role: "admin"}

// plan runs the full pipeline for a spec against the fixture.
func plan(t *testing.T, f *fixture, spec Spec) (*LogicalQueryPlan, error) {
	t.Helper()
	return Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf})
}

// compile plans and compiles, failing the test on any error.
func compile(t *testing.T, f *fixture, spec Spec) (CompiledQuery, *LogicalQueryPlan) {
	t.Helper()
	p, err := plan(t, f, spec)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	q, err := Compile(p)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return q, p
}

func wantCode(t *testing.T, err error, code ErrorCode) *PlanError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got nil", code)
	}
	var pe *PlanError
	if !errors.As(err, &pe) {
		t.Fatalf("expected a *PlanError, got %T: %v", err, err)
	}
	if pe.Code != code {
		t.Fatalf("expected code %s, got %s (%s)", code, pe.Code, pe.Message)
	}
	return pe
}

func detailOf(pe *PlanError, key string) any {
	for _, d := range pe.Details {
		if d.Key == key {
			return d.Value
		}
	}
	return nil
}

// shop is the demo-shop star: orders → customers, orders → products →
// categories → regions.
func shop() *fixture {
	f := newFixture()
	f.model("orders", map[string]semantic.FieldType{"status": semantic.FieldString, "placed_at": semantic.FieldTime, "customer_id": semantic.FieldNumber, "total_cents": semantic.FieldNumber, "id": semantic.FieldNumber})
	f.model("customers", map[string]semantic.FieldType{"country": semantic.FieldString, "id": semantic.FieldNumber})
	f.model("products", map[string]semantic.FieldType{"name": semantic.FieldString, "order_id": semantic.FieldNumber, "category_id": semantic.FieldNumber})
	f.model("categories", map[string]semantic.FieldType{"name": semantic.FieldString, "region_id": semantic.FieldNumber, "id": semantic.FieldNumber})
	f.model("regions", map[string]semantic.FieldType{"name": semantic.FieldString, "id": semantic.FieldNumber})
	f.sum("orders", "total_cents_sum", "total_cents")
	f.distinct("orders", "distinct_customers", "customer_id")
	f.join("orders", "customers", CardManyToOne, "customer_id", "id")
	f.join("orders", "products", CardOneToMany, "id", "order_id")
	f.join("products", "categories", CardManyToOne, "category_id", "id")
	f.join("categories", "regions", CardManyToOne, "region_id", "id")
	return f
}

// ---- the regression suite for the join planner ------------------------------

// TestJoinOneHop: a direct many_to_one relationship.
func TestJoinOneHop(t *testing.T) {
	q, p := compile(t, shop(), Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Limit: 10})
	want := `SELECT "customers"."country" AS "customers.country", SUM("orders"."total_cents") AS "orders.total_cents_sum"` +
		` FROM "orders" LEFT JOIN "customers" AS "customers" ON "orders"."customer_id" = "customers"."id"` +
		` GROUP BY "customers"."country" LIMIT 10`
	if q.SQL != want {
		t.Fatalf("\n got %s\nwant %s", q.SQL, want)
	}
	if len(p.Joins) != 1 || p.Joins[0].ToModel != "customers" || p.Joins[0].Cardinality != CardManyToOne {
		t.Fatalf("joins: %+v", p.Joins)
	}
}

// TestJoinTwoHopIsTheOriginalDefect: categories is two hops away through
// products. Before the planner existed, the compiler dropped the hop through
// products and joined categories straight to orders on a column orders does
// not have. Both the intermediate JOIN and its ON clause are pinned here.
func TestJoinTwoHopIsTheOriginalDefect(t *testing.T) {
	q, p := compile(t, shop(), Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "categories.name"}}, Limit: 10})
	want := `SELECT "categories"."name" AS "categories.name", COUNT(DISTINCT "orders"."customer_id") AS "orders.distinct_customers"` +
		` FROM "orders"` +
		` LEFT JOIN "products" AS "products" ON "orders"."id" = "products"."order_id"` +
		` LEFT JOIN "categories" AS "categories" ON "products"."category_id" = "categories"."id"` +
		` GROUP BY "categories"."name" LIMIT 10`
	if q.SQL != want {
		t.Fatalf("two-hop join is wrong:\n got %s\nwant %s", q.SQL, want)
	}
	if len(p.Joins) != 2 || p.Joins[0].ToModel != "products" || p.Joins[1].ToModel != "categories" {
		t.Fatalf("every intermediate hop must be generated in order: %+v", p.Joins)
	}
	// The old compiler joined categories straight to orders on a column
	// orders does not have.
	if strings.Contains(q.SQL, `"orders"."category_id"`) || strings.Contains(q.SQL, `"categories"."order_id"`) {
		t.Fatalf("the ON clause must join categories to products, not to orders: %s", q.SQL)
	}
}

// TestJoinThreeHop: regions is three hops away; all three are generated.
func TestJoinThreeHop(t *testing.T) {
	q, p := compile(t, shop(), Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 10})
	want := ` FROM "orders"` +
		` LEFT JOIN "products" AS "products" ON "orders"."id" = "products"."order_id"` +
		` LEFT JOIN "categories" AS "categories" ON "products"."category_id" = "categories"."id"` +
		` LEFT JOIN "regions" AS "regions" ON "categories"."region_id" = "regions"."id"`
	if !strings.Contains(q.SQL, want) {
		t.Fatalf("three-hop join is wrong:\n got %s\nwant …%s…", q.SQL, want)
	}
	if len(p.Joins) != 3 {
		t.Fatalf("expected three hops, got %+v", p.Joins)
	}
}

// TestJoinReverseTraversal: the relationship is declared orders → customers
// but the query is rooted at customers. It is traversed backwards, which
// turns many_to_one into one_to_many.
func TestJoinReverseTraversal(t *testing.T) {
	f := shop()
	f.distinct("customers", "distinct_countries", "country")
	q, p := compile(t, f, Spec{Model: "customers", Measures: []string{"distinct_countries"}, Dimensions: []DimensionSpec{{Name: "orders.status"}}, Limit: 5})
	want := `SELECT "orders"."status" AS "orders.status", COUNT(DISTINCT "customers"."country") AS "customers.distinct_countries"` +
		` FROM "customers" LEFT JOIN "orders" AS "orders" ON "customers"."id" = "orders"."customer_id"` +
		` GROUP BY "orders"."status" LIMIT 5`
	if q.SQL != want {
		t.Fatalf("\n got %s\nwant %s", q.SQL, want)
	}
	if p.Joins[0].Forward || p.Joins[0].Cardinality != CardOneToMany {
		t.Fatalf("a reversed many_to_one must be reported as one_to_many: %+v", p.Joins[0])
	}
	// The reversed hop fans out, so an inflating aggregate is refused — and
	// the message describes the hop the way the plan traverses it, with the
	// traversal's cardinality, never by the relationship's identifier.
	_, err := plan(t, f, Spec{Model: "customers", Measures: []string{"orders.total_cents_sum"}, Limit: 5})
	pe := wantCode(t, err, CodeFanOut)
	if want := "the relationship customers → orders (orders.customer_id = customers.id) is one_to_many"; !strings.Contains(pe.Message, want) {
		t.Fatalf("message must name the hop as traversed:\n got %s\nwant …%s…", pe.Message, want)
	}

}

// TestJoinMultiplePathsUniqueShortestWins: regions is reachable in two hops
// via customers and in three via products → categories. The unique shortest
// path is used and the longer one is only reported.
func TestJoinMultiplePathsUniqueShortestWins(t *testing.T) {
	f := shop()
	f.join("customers", "regions", CardManyToOne, "region_id", "id")
	f.dims = append(f.dims, semantic.Dimension{ID: "d-customers-region_id", ModelID: f.modelID("customers"), Name: "region_id", Type: semantic.FieldNumber, Column: "region_id"})
	p, err := plan(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Joins) != 2 || p.Joins[0].ToModel != "customers" || p.Joins[1].ToModel != "regions" {
		t.Fatalf("the two-hop path via customers must win: %+v", p.Joins)
	}
	if p.Joins[1].Edge.FromModel != "customers" || p.Joins[1].Edge.FromColumn != "region_id" {
		t.Fatalf("the chosen hop must be the customers → regions relationship: %+v", p.Joins[1])
	}
	found := false
	for _, d := range p.Diagnostics {
		if d.Code == "longer_join_paths_ignored" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the ignored longer path must be reported: %+v", p.Diagnostics)
	}
}

// TestJoinAmbiguousPathsRejected: two equally short paths reach regions,
// through customers and through products. The planner never picks one; it
// refuses and lists both. An explicit join_paths settles it — and may also
// choose a longer route deliberately.
func TestJoinAmbiguousPathsRejected(t *testing.T) {
	f := shop()
	f.join("customers", "regions", CardManyToOne, "region_id", "id")
	f.join("products", "regions", CardManyToOne, "region_id", "id")
	spec := Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 5}

	_, err := plan(t, f, spec)
	pe := wantCode(t, err, CodeAmbiguousJoin)
	candidates, _ := detailOf(pe, "candidates").([]any)
	if len(candidates) != 2 {
		t.Fatalf("both candidate paths must be listed, got %v", pe.Details)
	}
	for _, c := range candidates {
		if !strings.Contains(fmt.Sprint(c), "-> regions") {
			t.Fatalf("a candidate must name the path to regions: %v", c)
		}
	}

	for _, tc := range []struct {
		via []string
		hop string
	}{
		{[]string{"customers", "regions"}, `"customers"."region_id" = "regions"."id"`},
		{[]string{"products", "regions"}, `"products"."region_id" = "regions"."id"`},
		{[]string{"products", "categories", "regions"}, `"categories"."region_id" = "regions"."id"`},
	} {
		chosen := spec
		chosen.JoinPaths = []JoinPathHint{{To: "regions", Via: tc.via}}
		q, p := compile(t, f, chosen)
		if !strings.Contains(q.SQL, tc.hop) {
			t.Fatalf("via %v: expected %s in\n%s", tc.via, tc.hop, q.SQL)
		}
		if len(p.Joins) != len(tc.via) {
			t.Fatalf("via %v: every hop of the explicit path must be joined: %+v", tc.via, p.Joins)
		}
	}
}

// TestJoinParallelRelationshipsNeedAKnownKey: two relationships join the
// same two models on different keys. A bare model list cannot choose.
func TestJoinParallelRelationshipsNeedAKnownKey(t *testing.T) {
	f := newFixture()
	f.model("orders", map[string]semantic.FieldType{"customer_id": semantic.FieldNumber, "referrer_id": semantic.FieldNumber})
	f.model("customers", map[string]semantic.FieldType{"country": semantic.FieldString, "id": semantic.FieldNumber})
	f.join("orders", "customers", CardManyToOne, "customer_id", "id")
	f.join("orders", "customers", CardManyToOne, "referrer_id", "id")
	_, err := plan(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Limit: 5})
	pe := wantCode(t, err, CodeAmbiguousJoin)
	if len(detailOf(pe, "candidates").([]any)) != 2 {
		t.Fatalf("both relationships must be listed: %v", pe.Details)
	}
	chosen := Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Limit: 5,
		JoinPaths: []JoinPathHint{{To: "customers", Via: []string{"customers#j-002-orders-customers"}}}}
	q, _ := compile(t, f, chosen)
	if !strings.Contains(q.SQL, `"orders"."referrer_id" = "customers"."id"`) {
		t.Fatalf("the pinned relationship must be used: %s", q.SQL)
	}
}

// TestJoinInvalidPaths: explicit paths that do not exist are refused with
// the reason.
func TestJoinInvalidPaths(t *testing.T) {
	f := shop()
	base := Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 5}
	cases := []struct {
		name string
		hint JoinPathHint
		want string
	}{
		{"ends elsewhere", JoinPathHint{To: "regions", Via: []string{"products"}}, "ends at"},
		{"no such relationship", JoinPathHint{To: "regions", Via: []string{"customers", "regions"}}, "no relationship connects"},
		{"visits a model twice", JoinPathHint{To: "regions", Via: []string{"products", "categories", "products", "categories", "regions"}}, "twice"},
		{"unknown relationship id", JoinPathHint{To: "regions", Via: []string{"products#nope", "categories", "regions"}}, "no relationship connects"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := base
			spec.JoinPaths = []JoinPathHint{tc.hint}
			_, err := plan(t, f, spec)
			pe := wantCode(t, err, CodeInvalidJoinHint)
			if !strings.Contains(pe.Message, tc.want) {
				t.Fatalf("message should mention %q: %s", tc.want, pe.Message)
			}
		})
	}
	// A path for a model the query does not reference is also invalid.
	spec := base
	spec.JoinPaths = []JoinPathHint{{To: "customers", Via: []string{"customers"}}}
	_, err := plan(t, f, spec)
	pe := wantCode(t, err, CodeInvalidJoinHint)
	if !strings.Contains(pe.Message, "does not reference") {
		t.Fatalf("message: %s", pe.Message)
	}
}

// TestJoinCyclesDetected: a relationship cycle is reported and never
// traversed; the plan still resolves deterministically.
func TestJoinCyclesDetected(t *testing.T) {
	f := newFixture()
	f.model("a", map[string]semantic.FieldType{"b_id": semantic.FieldNumber, "c_id": semantic.FieldNumber})
	f.model("b", map[string]semantic.FieldType{"a_id": semantic.FieldNumber, "c_id": semantic.FieldNumber, "name": semantic.FieldString})
	f.model("c", map[string]semantic.FieldType{"a_id": semantic.FieldNumber, "name": semantic.FieldString})
	f.join("a", "b", CardManyToOne, "b_id", "a_id")
	f.join("b", "c", CardManyToOne, "c_id", "a_id")
	f.join("c", "a", CardManyToOne, "a_id", "c_id")
	f.distinct("a", "distinct_a", "c_id")
	spec := Spec{Model: "a", Measures: []string{"distinct_a"}, Dimensions: []DimensionSpec{{Name: "c.name"}}, Limit: 5}
	p, err := plan(t, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Joins) != 1 || p.Joins[0].ToModel != "c" || p.Joins[0].Forward {
		t.Fatalf("c is one hop away, traversed backwards: %+v", p.Joins)
	}
	reported := false
	for _, d := range p.Diagnostics {
		if d.Code == "join_cycle" {
			reported = true
		}
	}
	if !reported {
		t.Fatalf("the cycle must be reported: %+v", p.Diagnostics)
	}
	// Declaring the same relationships in another order changes nothing.
	first, _ := p.CanonicalJSON()
	for i := 0; i < 20; i++ {
		shuffled := *f
		shuffled.joins = append([]semantic.Join(nil), f.joins...)
		rand.Shuffle(len(shuffled.joins), func(i, j int) { shuffled.joins[i], shuffled.joins[j] = shuffled.joins[j], shuffled.joins[i] })
		again, err := plan(t, &shuffled, spec)
		if err != nil {
			t.Fatal(err)
		}
		other, _ := again.CanonicalJSON()
		if string(other) != string(first) {
			t.Fatalf("plan depends on declaration order:\n%s\n%s", first, other)
		}
	}
}

// TestJoinCardinalities: one_to_one and many_to_one allow any aggregate.
func TestJoinCardinalities(t *testing.T) {
	for _, tc := range []struct{ cardinality string }{{CardOneToOne}, {CardManyToOne}} {
		f := newFixture()
		f.model("orders", map[string]semantic.FieldType{"x_id": semantic.FieldNumber, "amount": semantic.FieldNumber})
		f.model("x", map[string]semantic.FieldType{"id": semantic.FieldNumber, "label": semantic.FieldString})
		f.sum("orders", "amount_sum", "amount")
		f.join("orders", "x", tc.cardinality, "x_id", "id")
		if _, p := compile(t, f, Spec{Model: "orders", Measures: []string{"amount_sum"}, Dimensions: []DimensionSpec{{Name: "x.label"}}, Limit: 5}); p.Joins[0].Cardinality != tc.cardinality {
			t.Fatalf("%s: cardinality must be preserved: %+v", tc.cardinality, p.Joins)
		}
	}
}

// TestFanOutScenarios covers every way a one_to_many hop can meet an
// aggregate.
func TestFanOutScenarios(t *testing.T) {
	spec := func(measures ...string) Spec {
		return Spec{Model: "orders", Measures: measures, Dimensions: []DimensionSpec{{Name: "products.name"}}, Limit: 5}
	}
	t.Run("one_to_many inflates sum", func(t *testing.T) {
		_, err := plan(t, shop(), spec("total_cents_sum"))
		pe := wantCode(t, err, CodeFanOut)
		// The hop is named by its models and key columns; its identifier is a
		// UUID in a real deployment and belongs in the details only.
		if want := "the relationship orders → products (orders.id = products.order_id) is one_to_many"; !strings.Contains(pe.Message, want) {
			t.Fatalf("message:\n got %s\nwant …%s…", pe.Message, want)
		}
		if strings.Contains(pe.Message, `"`) || fmt.Sprint(detailOf(pe, "relationship")) == "<nil>" {
			t.Fatalf("the identifier belongs in the details: %s %v", pe.Message, pe.Details)
		}
	})
	t.Run("count_distinct is exact", func(t *testing.T) {
		if _, p := compile(t, shop(), spec("distinct_customers")); p.Joins[0].Cardinality != CardOneToMany {
			t.Fatalf("the one_to_many hop must be kept for a distinct measure: %+v", p.Joins)
		}
	})
	t.Run("a derived measure with one inflating leaf is refused", func(t *testing.T) {
		f := shop()
		f.derived("orders", "avg_order_value", "total_cents_sum / row_count")
		pe := wantCode(t, func() error { _, err := plan(t, f, spec("avg_order_value")); return err }(), CodeFanOut)
		if !strings.Contains(fmt.Sprint(detailOf(pe, "measure")), "sum") {
			t.Fatalf("the offending leaf must be named: %v", pe.Details)
		}
	})
	t.Run("a derived measure of distincts is allowed", func(t *testing.T) {
		f := shop()
		f.distinct("orders", "distinct_orders", "order_id")
		f.derived("orders", "customers_per_order", "distinct_customers / distinct_orders")
		compile(t, f, spec("customers_per_order"))
	})
	t.Run("two independent one_to_many hops with distincts", func(t *testing.T) {
		f := shop()
		f.model("shipments", map[string]semantic.FieldType{"order_id": semantic.FieldNumber, "id": semantic.FieldNumber})
		f.join("orders", "shipments", CardOneToMany, "id", "order_id")
		f.distinct("shipments", "distinct_shipments", "id")
		p, err := plan(t, f, Spec{Model: "orders", Measures: []string{"distinct_customers", "shipments.distinct_shipments"}, Dimensions: []DimensionSpec{{Name: "products.name"}}, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Joins) != 2 {
			t.Fatalf("both hops must be joined: %+v", p.Joins)
		}
	})
}

// TestAggregationsAcrossMultipleRelationships: measures from the base model
// and from a joined model in one query, each over its own table.
func TestAggregationsAcrossMultipleRelationships(t *testing.T) {
	f := shop()
	f.sum("customers", "credit_sum", "id")
	q, _ := compile(t, f, Spec{Model: "orders", Measures: []string{"total_cents_sum", "customers.credit_sum"}, Dimensions: []DimensionSpec{{Name: "status"}}, Limit: 5})
	want := `SELECT "orders"."status" AS "orders.status", SUM("orders"."total_cents") AS "orders.total_cents_sum", SUM("customers"."id") AS "customers.credit_sum"` +
		` FROM "orders" LEFT JOIN "customers" AS "customers" ON "orders"."customer_id" = "customers"."id" GROUP BY "orders"."status" LIMIT 5`
	if q.SQL != want {
		t.Fatalf("\n got %s\nwant %s", q.SQL, want)
	}
}

// TestJoinUnreachableAndDropped: a model nothing connects to, and a
// relationship that had to be dropped, are both explained.
func TestJoinUnreachableAndDropped(t *testing.T) {
	f := shop()
	f.model("island", map[string]semantic.FieldType{"name": semantic.FieldString})
	_, err := plan(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "island.name"}}, Limit: 5})
	pe := wantCode(t, err, CodeNoJoinPath)
	if detailOf(pe, "model") != "island" {
		t.Fatalf("details: %v", pe.Details)
	}

	g := newFixture()
	g.model("orders", map[string]semantic.FieldType{"x_id": semantic.FieldNumber})
	g.model("x", map[string]semantic.FieldType{"id": semantic.FieldNumber, "name": semantic.FieldString})
	g.joins = append(g.joins, semantic.Join{ID: "j-bad", ModelID: g.modelID("orders"), ToModelID: g.modelID("x"), Type: "left", Cardinality: "sometimes", FromColumn: "x_id", ToColumn: "id"})
	_, err = plan(t, g, Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "x.name"}}, Limit: 5})
	pe = wantCode(t, err, CodeJoinDefinition)
	if !strings.Contains(pe.Message, "cardinality") {
		t.Fatalf("the definition error must name the cause: %s", pe.Message)
	}
	// A query that does not need x is not affected by its bad relationship.
	if _, err := plan(t, g, Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 5}); err != nil {
		t.Fatalf("an unrelated bad relationship must not break this query: %v", err)
	}
}

// TestPlanIsIndependentOfInputOrder: the same semantic content in any row
// order yields the same plan and SQL.
func TestPlanIsIndependentOfInputOrder(t *testing.T) {
	f := shop()
	spec := Spec{
		Model: "orders", Measures: []string{"total_cents_sum", "distinct_customers"},
		Dimensions: []DimensionSpec{{Name: "customers.country"}, {Name: "placed_at", Grain: "month"}},
		Filters:    []FilterSpec{{Field: "status", Op: OpIn, Value: []any{"paid", "shipped"}}},
		Sort:       []SortSpec{{Field: "placed_at", Dir: SortDesc}}, Limit: 200,
	}
	first, p := compile(t, f, spec)
	want, _ := p.CanonicalJSON()
	for i := 0; i < 25; i++ {
		shuffled := *f
		shuffled.models = append([]semantic.Model(nil), f.models...)
		shuffled.dims = append([]semantic.Dimension(nil), f.dims...)
		shuffled.measures = append([]semantic.Measure(nil), f.measures...)
		shuffled.joins = append([]semantic.Join(nil), f.joins...)
		rand.Shuffle(len(shuffled.models), func(i, j int) { shuffled.models[i], shuffled.models[j] = shuffled.models[j], shuffled.models[i] })
		rand.Shuffle(len(shuffled.dims), func(i, j int) { shuffled.dims[i], shuffled.dims[j] = shuffled.dims[j], shuffled.dims[i] })
		rand.Shuffle(len(shuffled.measures), func(i, j int) {
			shuffled.measures[i], shuffled.measures[j] = shuffled.measures[j], shuffled.measures[i]
		})
		rand.Shuffle(len(shuffled.joins), func(i, j int) { shuffled.joins[i], shuffled.joins[j] = shuffled.joins[j], shuffled.joins[i] })
		q, p := compile(t, &shuffled, spec)
		got, _ := p.CanonicalJSON()
		if string(got) != string(want) || q.SQL != first.SQL || fmt.Sprint(q.Params) != fmt.Sprint(first.Params) {
			t.Fatalf("iteration %d: plan or SQL depends on input order", i)
		}
	}
}

// TestPlanDeterministicSameSpecSameVersion: the DoD property — same spec +
// same semantic version + same as-of time ⇒ byte-identical plan and SQL.
func TestPlanDeterministicSameSpecSameVersion(t *testing.T) {
	f := shop()
	spec := Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "placed_at", Grain: "day"}},
		Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "last_7_days"}}, Limit: 100}
	var wantSQL, wantHash string
	var wantParams []any
	for i := 0; i < 100; i++ {
		q, p := compile(t, f, spec)
		h, _ := p.Hash()
		if i == 0 {
			wantSQL, wantParams, wantHash = q.SQL, q.Params, h
			continue
		}
		if q.SQL != wantSQL || h != wantHash || fmt.Sprint(q.Params) != fmt.Sprint(wantParams) {
			t.Fatalf("run %d differs", i)
		}
	}
	// The as-of time is part of the plan: another day is another query.
	laterPlan, err := Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf.AddDate(0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	other, err := laterPlan.Hash()
	if err != nil {
		t.Fatal(err)
	}
	if other == wantHash {
		t.Fatal("a relative range must resolve differently on another day")
	}
	// …and the semantic version is part of the plan.
	v2 := f.layer()
	v2.Version = 2
	bumped, err := Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: v2, AsOf: testAsOf})
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := bumped.Hash()
	if h2 == wantHash {
		t.Fatal("another semantic version must yield another plan")
	}
}

// TestPlanHashIgnoresTheRequestTime: two requests for "today" hours apart
// mean the same query and share a cache entry; another day is another query.
func TestPlanHashIgnoresTheRequestTime(t *testing.T) {
	spec := Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "today"}}, Limit: 10}
	hashAt := func(asOf time.Time) string {
		p, err := Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: shop().layer(), AsOf: asOf})
		if err != nil {
			t.Fatal(err)
		}
		h, err := p.Hash()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	morning := hashAt(time.Date(2026, 6, 15, 8, 0, 0, 0, time.UTC))
	evening := hashAt(time.Date(2026, 6, 15, 21, 30, 0, 0, time.UTC))
	if morning != evening {
		t.Fatal("two requests on the same day must hash the same")
	}
	if morning == hashAt(time.Date(2026, 6, 16, 8, 0, 0, 0, time.UTC)) {
		t.Fatal("another day is another query")
	}
	// The recorded as-of time still tells the two plans apart.
	first, _ := Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: shop().layer(), AsOf: time.Date(2026, 6, 15, 8, 0, 0, 0, time.UTC)})
	if first.TimeOps[0].AsOf != "2026-06-15T08:00:00Z" {
		t.Fatalf("as-of must be recorded for explain: %s", first.TimeOps[0].AsOf)
	}
}
