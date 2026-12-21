package http

import (
	"testing"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/ports"
)

// TestExplainMapping checks that every shape the planner can produce
// survives the mapping onto the API schema.
func TestExplainMapping(t *testing.T) {
	base := app.QueryExplanation{
		SemanticVersion: 3, BaseModel: "orders", Table: "sales.orders",
		Joins: []querying.JoinStep{{
			Edge:    querying.JoinEdge{ID: "j1", FromModel: "orders", ToModel: "customers", Type: "left", Cardinality: querying.CardManyToOne, FromColumn: "customer_id", ToColumn: "id"},
			Forward: true, FromModel: "orders", ToModel: "customers", Cardinality: querying.CardManyToOne, ToTable: "customers",
		}},
		Dimensions: []querying.DimensionNode{{Field: querying.FieldRef{Model: "orders", Name: "placed_at", Column: "placed_at", Type: "time"}, Grain: "month", Label: "orders.placed_at@month"}},
		Measures: []querying.MeasureNode{
			{Field: querying.FieldRef{Model: "orders", Name: "revenue"}, Agg: "sum", Label: "orders.revenue"},
			{Field: querying.FieldRef{Model: "orders", Name: "aov"}, Derived: &querying.Expr{Kind: querying.ExprDiv, X: &querying.Expr{Kind: querying.ExprAgg, Agg: &querying.MeasureNode{Field: querying.FieldRef{Model: "orders", Name: "revenue"}, Agg: "sum"}}, Y: &querying.Expr{Kind: querying.ExprNum, Number: 2}}, Label: "orders.aov"},
		},
		Sort:        []querying.SortNode{{Label: "orders.revenue", Desc: true}},
		Limit:       10,
		Diagnostics: []querying.Diagnostic{{Code: "join_pruned", Severity: "info", Message: "unused join removed"}},
		SQL:         `SELECT 1 WHERE a = $1 AND b IN ($2, $3)`, ParamCount: 3, PlanHash: "abc",
	}
	cases := map[string]*app.QueryExplanation{
		"plain":                &base,
		"string filter":        withFilter(&base, querying.FilterNode{Field: querying.FieldRef{Model: "orders", Name: "status", Column: "status", Type: "string"}, Op: querying.OpEq, Values: []any{"paid"}, Source: "user"}),
		"number filter":        withFilter(&base, querying.FilterNode{Field: querying.FieldRef{Model: "orders", Name: "amount", Column: "amount", Type: "number"}, Op: querying.OpGt, Values: []any{1.5}, Source: "user"}),
		"integer filter":       withFilter(&base, querying.FilterNode{Field: querying.FieldRef{Model: "orders", Name: "amount", Column: "amount", Type: "number"}, Op: querying.OpGt, Values: []any{float64(7)}, Source: "user"}),
		"boolean filter":       withFilter(&base, querying.FilterNode{Field: querying.FieldRef{Model: "orders", Name: "active", Column: "active", Type: "boolean"}, Op: querying.OpIsTrue, Values: []any{}, Source: "user"}),
		"relative filter":      withFilter(&base, querying.FilterNode{Field: querying.FieldRef{Model: "orders", Name: "placed_at", Column: "placed_at", Type: "time"}, Op: querying.OpRelative, Values: []any{"2026-06-15T00:00:00+03:30", "2026-06-16T00:00:00+03:30"}, Source: "user"}),
		"policy":               withPolicy(&base),
		"restrictions":         withRestrictions(&base),
		"estimate":             withEstimate(&base),
		"estimate empty nodes": withEstimateNodes(&base, []ports.ExplainNode{}),
	}
	for name, in := range cases {
		out, err := jsonRoundtrip[*app.QueryExplanation, QueryExplainResponse](in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out.Sql != in.SQL || out.ParamCount != in.ParamCount || len(out.Joins) != 1 || len(out.Measures) != 2 || out.Limit != 10 {
			t.Errorf("%s: lost content: %+v", name, out)
		}
	}
}

func withFilter(base *app.QueryExplanation, f querying.FilterNode) *app.QueryExplanation {
	out := *base
	out.Filters = []querying.FilterNode{f}
	return &out
}

func withPolicy(base *app.QueryExplanation) *app.QueryExplanation {
	out := *base
	out.Policy = &querying.SecurityPredicate{PolicyVersion: "p-7", Predicates: []querying.FilterNode{{Field: querying.FieldRef{Model: "orders", Name: "region", Column: "region", Type: "string"}, Op: querying.OpIn, Source: "policy"}}}
	return &out
}

func withRestrictions(base *app.QueryExplanation) *app.QueryExplanation {
	out := *base
	out.Restrictions = &querying.ColumnRestriction{PolicyVersion: "p-7", Hidden: []string{"orders.margin"}}
	return &out
}

func withEstimate(base *app.QueryExplanation) *app.QueryExplanation {
	return withEstimateNodes(base, []ports.ExplainNode{{Node: "Aggregate", TotalCost: 15.25, Rows: 3}, {Depth: 1, Node: "Seq Scan", Relation: "orders", Index: "orders_pkey", TotalCost: 12.07, Rows: 300}})
}

func withEstimateNodes(base *app.QueryExplanation, nodes []ports.ExplainNode) *app.QueryExplanation {
	out := *base
	out.Estimate = &ports.ExplainResult{PlanningMS: 0.123, Nodes: nodes}
	return &out
}
