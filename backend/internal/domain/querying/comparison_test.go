package querying

// Period comparison (SEM-13): the query's one user time range is shifted
// and a second plan runs over it; the answers merge at execution.

import (
	"testing"
	"time"
)

func compared(t *testing.T, f *fixture, compare ComparisonType, filters []FilterSpec) (*LogicalQueryPlan, error) {
	t.Helper()
	return Plan(PlanInput{
		Spec:      Spec{Model: "orders", Measures: []string{"row_count"}, Filters: filters, Limit: 10, Compare: &Comparison{Type: compare}},
		Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf,
	})
}

func TestPeriodComparisonShiftsTheRange(t *testing.T) {
	f := shop()
	between := []FilterSpec{{Field: "placed_at", Op: OpBetween, Value: []any{"2026-06-11", "2026-06-13"}}}
	// Date-only bounds compare against date-only bounds. The upper bound
	// was widened first (June 11 through the 13th is three days: [06-11,
	// 06-14)), so previous_period is the three days before it.
	cases := []struct {
		compare ComparisonType
		from    string
		to      string
	}{
		{ComparePreviousPeriod, "2026-06-08", "2026-06-11"},
		{ComparePreviousMonth, "2026-05-11", "2026-05-14"},
		{ComparePreviousQuarter, "2026-03-11", "2026-03-14"},
		{ComparePreviousYear, "2025-06-11", "2025-06-14"},
	}
	for _, tc := range cases {
		p, err := compared(t, f, tc.compare, between)
		if err != nil {
			t.Fatalf("%s: %v", tc.compare, err)
		}
		if p.Comparison == nil {
			t.Fatalf("%s: no comparison planned", tc.compare)
		}
		if p.Comparison.From != tc.from || p.Comparison.To != tc.to {
			t.Errorf("%s: bounds %s..%s, want %s..%s", tc.compare, p.Comparison.From, p.Comparison.To, tc.from, tc.to)
		}
		// The sibling plan carries the shifted bounds in its filter values
		// and drops the comparison itself.
		sibling := p.ComparisonQuery()
		if sibling.Comparison != nil {
			t.Fatalf("%s: the sibling must not compare again", tc.compare)
		}
		found := false
		for _, node := range sibling.Filters {
			if node.Field.Key() == "orders.placed_at" && len(node.Values) == 2 && node.Values[0] == tc.from && node.Values[1] == tc.to {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: the sibling's filter values are not shifted: %+v", tc.compare, sibling.Filters)
		}
		if _, err := Compile(sibling); err != nil {
			t.Fatalf("%s: the sibling must compile: %v", tc.compare, err)
		}
	}

	// Datetime bounds shift as instants and stay instants.
	p, err := compared(t, f, ComparePreviousPeriod, []FilterSpec{{Field: "placed_at", Op: OpBetween, Value: []any{"2026-06-11T08:00:00Z", "2026-06-13T08:00:00Z"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Comparison.From != "2026-06-09T08:00:00Z" || p.Comparison.To != "2026-06-11T08:00:00Z" {
		t.Fatalf("datetime bounds shift by the range length: %+v", p.Comparison)
	}
}

func TestPeriodComparisonOfARelativeRange(t *testing.T) {
	f := shop()
	p, err := compared(t, f, ComparePreviousPeriod, []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "last_7_days"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Comparison == nil || p.Comparison.From == "" {
		t.Fatalf("the comparison shifts the resolved bounds: %+v", p.Comparison)
	}
	// The main bounds are last_7_days from the as-of day: [day-6, day+1).
	// The comparison is the 7 days before that.
	from, _ := time.Parse(time.RFC3339, p.TimeOps[0].From)
	mainLen := p.TimeOps[0].To // sanity: the main range is recorded
	if mainLen == "" || p.Comparison.From == p.TimeOps[0].From {
		t.Fatalf("the comparison must differ from the main range: %+v vs %+v", p.TimeOps[0], p.Comparison)
	}
	_ = from
}

func TestPeriodComparisonNeedsExactlyOneTimeRange(t *testing.T) {
	f := shop()
	if _, err := compared(t, f, ComparePreviousPeriod, []FilterSpec{{Field: "status", Op: OpEq, Value: "paid"}}); codeOf(err) != CodeInvalidSpec {
		t.Fatalf("no time range: %v", err)
	}
	pe := wantCode(t, func() error {
		_, err := compared(t, f, ComparePreviousPeriod, []FilterSpec{{Field: "status", Op: OpEq, Value: "paid"}})
		return err
	}(), CodeInvalidSpec)
	if detailOf(pe, "loc") == "<nil>" {
		t.Fatalf("the refusal names the problem: %v", pe.Details)
	}
	// Two time ranges: the shift is ambiguous.
	_, err := compared(t, f, ComparePreviousPeriod, []FilterSpec{
		{Field: "placed_at", Op: OpRelative, Value: "last_7_days"},
		{Field: "orders.placed_at", Op: OpBetween, Value: []any{"2026-01-01", "2026-02-01"}},
	})
	if codeOf(err) != CodeInvalidSpec || !contains(err.Error(), "one time range") {
		t.Fatalf("two ranges: %v", err)
	}
	// An unknown comparison type.
	if _, err := compared(t, f, ComparisonType("previous_epoch"), []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "today"}}); codeOf(err) != CodeInvalidSpec {
		t.Fatalf("unknown type: %v", err)
	}
}

func TestPeriodComparisonIsPartOfThePlanAndTheKey(t *testing.T) {
	f := shop()
	filters := []FilterSpec{{Field: "placed_at", Op: OpBetween, Value: []any{"2026-06-11", "2026-06-13"}}}
	plain, err := Plan(PlanInput{Spec: Spec{Model: "orders", Measures: []string{"row_count"}, Filters: filters, Limit: 10}, Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf})
	if err != nil {
		t.Fatal(err)
	}
	comparedPlan, err := compared(t, f, ComparePreviousPeriod, filters)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Comparison != nil {
		t.Fatal("no comparison without a compare field")
	}
	h1, _ := plain.Hash()
	h2, _ := comparedPlan.Hash()
	if h1 == h2 {
		t.Fatal("the comparison must change the plan identity")
	}
	// The shifted bounds are in the canonical form; the as-of is not.
	if !contains(canonicalOf(comparedPlan), `"comparison"`) {
		t.Fatal("the comparison is part of the canonical plan")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || index(s, sub) >= 0)
}

func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func canonicalOf(p *LogicalQueryPlan) string {
	raw, _ := p.CanonicalJSON()
	return string(raw)
}
