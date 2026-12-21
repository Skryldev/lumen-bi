package metrics

import "testing"

func graphFor(t *testing.T, formulas map[string]string, leaves []string) *DependencyGraph {
	t.Helper()
	return NewDependencyGraph(formulas, leaves)
}

func TestGraphResolveOrder(t *testing.T) {
	g := graphFor(t, map[string]string{
		"total_revenue":  "revenue_sum",
		"order_count":    "orders_count",
		"aov":            "total_revenue / order_count",
		"revenue_growth": "(aov - prev_aov) / prev_aov",
		"prev_aov":       "prev_revenue / prev_orders",
	}, []string{"revenue_sum", "orders_count", "prev_revenue", "prev_orders"})
	order, err := g.ResolveOrder([]string{"revenue_growth"})
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, name := range order {
		pos[name] = i
	}
	for _, dep := range []string{"total_revenue", "order_count", "prev_aov", "aov"} {
		if _, ok := pos[dep]; !ok {
			t.Fatalf("%q missing from resolution order %v", dep, order)
		}
	}
	if pos["aov"] > pos["revenue_growth"] || pos["prev_aov"] > pos["aov"] || pos["total_revenue"] > pos["aov"] {
		t.Fatalf("dependency order violated: %v", order)
	}
}

func TestGraphUnknownReference(t *testing.T) {
	g := graphFor(t, map[string]string{"aov": "total_revenue / missing_metric"}, []string{"total_revenue"})
	_, err := g.ResolveOrder([]string{"aov"})
	if err == nil || !contains(err.Error(), "unknown metric") {
		t.Fatalf("unknown reference must be reported, got %v", err)
	}
}

func TestGraphCycleDetection(t *testing.T) {
	g := graphFor(t, map[string]string{
		"a": "b",
		"b": "c",
		"c": "a",
		"d": "a",
	}, nil)
	if _, cyclic := g.CycleFrom("a"); !cyclic {
		t.Fatal("cycle must be detected")
	}
	_, err := g.ResolveOrder([]string{"d"})
	if err == nil || !contains(err.Error(), "cyclic") {
		t.Fatalf("resolution must fail on cycle, got %v", err)
	}
}

func TestGraphImpact(t *testing.T) {
	g := graphFor(t, map[string]string{
		"revenue":   "revenue_sum",
		"aov":       "revenue / orders",
		"growth":    "aov / prev",
		"unrelated": "other_sum",
	}, []string{"revenue_sum", "orders"})
	impact := g.Impact("revenue")
	if len(impact) != 2 || impact[0] != "aov" || impact[1] != "growth" {
		t.Fatalf("impact of revenue must be [aov growth], got %v", impact)
	}
	if len(g.Impact("unrelated")) != 0 {
		t.Fatal("unrelated metric has no downstream impact")
	}
}

func TestMetricValidate(t *testing.T) {
	valid := Metric{Name: "aov", ModelID: "m1", Formula: "revenue / orders", Format: FormatCurrency, Decimals: 2}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid metric rejected: %v", err)
	}
	noName := valid
	noName.Name = ""
	if err := noName.Validate(); err == nil {
		t.Fatal("missing name must be rejected")
	}
	noModel := valid
	noModel.ModelID = ""
	if err := noModel.Validate(); err == nil {
		t.Fatal("missing model must be rejected")
	}
	badFormula := valid
	badFormula.Formula = "revenue; DROP TABLE metrics"
	if err := badFormula.Validate(); err == nil {
		t.Fatal("injection formula must be rejected")
	}
	badFormat := valid
	badFormat.Format = "millions"
	if err := badFormat.Validate(); err == nil {
		t.Fatal("unknown format must be rejected")
	}
	badDecimals := valid
	badDecimals.Decimals = 99
	if err := badDecimals.Validate(); err == nil {
		t.Fatal("decimals out of range must be rejected")
	}
}

func TestFormulaErrorClassification(t *testing.T) {
	_, err := Parse("a /")
	if err == nil {
		t.Fatal("truncated formula must error")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
