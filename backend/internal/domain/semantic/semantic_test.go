package semantic

import (
	"strings"
	"testing"
)

func TestParseExpressionValid(t *testing.T) {
	cases := []struct {
		input  string
		idents []string
	}{
		{"a / b", []string{"a", "b"}},
		{"revenue / order_count", []string{"revenue", "order_count"}},
		{"(a + b) * 2", []string{"a", "b"}},
		{"-a + 3.5 * (b - c) / 2", []string{"a", "b", "c"}},
		{"margin_pct * 100", []string{"margin_pct"}},
		{"  spaced   +  out  ", []string{"spaced", "out"}},
	}
	for _, tc := range cases {
		node, err := ParseExpression(tc.input)
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.input, err)
			continue
		}
		got := CollectIdents(node)
		set := map[string]bool{}
		for _, id := range got {
			set[id] = true
		}
		for _, want := range tc.idents {
			if !set[want] {
				t.Errorf("%q: missing ident %q (got %v)", tc.input, want, got)
			}
		}
	}
}

func TestParseExpressionRejectsInjection(t *testing.T) {
	// Every attempt to smuggle SQL or non-arithmetic syntax must be rejected.
	injections := []string{
		"a; DROP TABLE users",
		"a' OR '1'='1",
		"SELECT 1",
		"a || b",
		"a -- comment",
		"/* */ a",
		"eval(a)",
		"a, b",
		"$",
		"a @ b",
		"'literal'",
		"a\n; delete",
		"1; 2",
		"a +",
		"(a",
		"",
		"   ",
		"a..b",
		"1.2.3",
		"@var",
		"\\",
		"\"quoted\"",
	}
	for _, input := range injections {
		if _, err := ParseExpression(input); err == nil {
			t.Errorf("%q: must be rejected", input)
		}
	}
}

func TestParseExpressionDivisionByZeroIsRuntimeConcern(t *testing.T) {
	// 1/0 parses fine — the SQL layer guards with NULLIF (Phase 5).
	node, err := ParseExpression("1 / 0")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	bin, ok := node.(ExprBinary)
	if !ok || bin.Op != '/' {
		t.Fatal("expected division node")
	}
}

func TestMeasureValidate(t *testing.T) {
	if err := (Measure{Name: "m", Agg: AggSum, Column: "amount"}).Validate(); err != nil {
		t.Errorf("agg measure: %v", err)
	}
	if err := (Measure{Name: "m", Agg: AggCount}).Validate(); err != nil {
		t.Errorf("count needs no column: %v", err)
	}
	if err := (Measure{Name: "m", Agg: "median", Column: "x"}).Validate(); err == nil {
		t.Error("unknown agg must be rejected")
	}
	if err := (Measure{Name: "m", Agg: AggSum}).Validate(); err == nil {
		t.Error("sum without column must be rejected")
	}
	if err := (Measure{Name: "m"}).Validate(); err == nil {
		t.Error("empty measure must be rejected")
	}
	if err := (Measure{Name: "m", Agg: AggSum, Column: "x", Derived: "a/b"}).Validate(); err == nil {
		t.Error("agg+derived together must be rejected")
	}
	if err := (Measure{Name: "m", Derived: "a/b"}).Validate(); err != nil {
		t.Errorf("derived measure: %v", err)
	}
	if err := (Measure{Name: "m", Derived: "drop table"}).Validate(); err == nil {
		t.Error("invalid derived expression must be rejected")
	}
}

func TestGraphFindPath(t *testing.T) {
	models := []Model{
		{ID: "orders"}, {ID: "customers"}, {ID: "products"}, {ID: "categories"}, {ID: "unlinked"},
	}
	joins := []Join{
		{ModelID: "orders", ToModelID: "customers", Cardinality: "many_to_one"},
		{ModelID: "orders", ToModelID: "products", Cardinality: "many_to_one"},
		{ModelID: "products", ToModelID: "categories", Cardinality: "many_to_one"},
	}
	g := NewGraph(models, joins)

	path, err := g.FindPath("orders", "categories")
	if err != nil {
		t.Fatalf("path orders→categories: %v", err)
	}
	if len(path.Steps) != 2 {
		t.Fatalf("expected 2 hops, got %d", len(path.Steps))
	}
	if path.Steps[0].ToModelID != "products" || path.Steps[1].ToModelID != "categories" {
		t.Fatalf("wrong path: %+v", path.Steps)
	}

	// same model: empty path
	if p, _ := g.FindPath("orders", "orders"); len(p.Steps) != 0 {
		t.Fatal("self path must be empty")
	}
	// unreachable
	if _, err := g.FindPath("orders", "unlinked"); err == nil ||
		!strings.Contains(err.Error(), "no join path") {
		t.Fatalf("unreachable must error with 'no join path', got %v", err)
	}
	// unknown model
	if _, err := g.FindPath("orders", "nope"); err == nil {
		t.Fatal("unknown target must error")
	}
}

func TestGraphCycleTermination(t *testing.T) {
	models := []Model{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	joins := []Join{
		{ModelID: "a", ToModelID: "b", Cardinality: "many_to_one"},
		{ModelID: "b", ToModelID: "c", Cardinality: "many_to_one"},
		{ModelID: "c", ToModelID: "a", Cardinality: "many_to_one"},
	}
	g := NewGraph(models, joins)
	if _, err := g.FindPath("a", "c"); err != nil {
		t.Fatalf("cycle graph path find must terminate and succeed: %v", err)
	}
}

func TestFanOutGuard(t *testing.T) {
	dimToFact := Path{Steps: []JoinStep{{Join: Join{Cardinality: "one_to_many"}}}}
	factToDim := Path{Steps: []JoinStep{{Join: Join{Cardinality: "many_to_one"}}}}

	if issue, bad := CheckFanOut(dimToFact, AggSum); !bad {
		t.Fatal("one_to_many path must trip the fan-out guard for sum")
	} else if !strings.Contains(issue.Why, "one_to_many") {
		t.Fatalf("why text: %q", issue.Why)
	}
	if _, bad := CheckFanOut(dimToFact, AggCountDistinct); bad {
		t.Fatal("count_distinct must be fan-out immune")
	}
	if _, bad := CheckFanOut(factToDim, AggSum); bad {
		t.Fatal("many_to_one path is safe")
	}
}
