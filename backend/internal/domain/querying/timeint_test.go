package querying

// Time intelligence remainder (SEM-12): period-to-date ranges and rolling
// windows, their canonical wire form, their bounds, and how they compose
// with period comparisons.

import (
	"testing"
	"time"
)

// boundsOf resolves one relative range at the fixture's as-of instant.
func boundsOf(t *testing.T, r RelativeDate, now time.Time) (string, string) {
	t.Helper()
	from, to := resolveRelative(r, now)
	return from, to
}

func TestPeriodToDateBounds(t *testing.T) {
	// June 15 2026 (Q2). Period-to-date runs from the period start through
	// the whole of today; this_* spans the entire period including future
	// days — the two must stay distinguishable.
	now := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		r    RelativeDate
		from string
		to   string
	}{
		{RelMonthToDate, "2026-06-01T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelQuarterToDate, "2026-04-01T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelYearToDate, "2026-01-01T00:00:00Z", "2026-06-16T00:00:00Z"},
		// this_month reaches the end of June; month_to_date stops today.
		{RelThisMonth, "2026-06-01T00:00:00Z", "2026-07-01T00:00:00Z"},
	}
	for _, tc := range cases {
		from, to := boundsOf(t, tc.r, now)
		if from != tc.from || to != tc.to {
			t.Errorf("%s: bounds %s..%s, want %s..%s", tc.r, from, to, tc.from, tc.to)
		}
	}
}

func TestRollingWindowBounds(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		r    RelativeDate
		from string
		to   string
	}{
		// Day-aligned: last_n_days:N is the N days ending today.
		{RelativeDate("last_n_days:14"), "2026-06-02T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelativeDate("last_n_days:1"), "2026-06-15T00:00:00Z", "2026-06-16T00:00:00Z"},
		// Month-aligned: last_n_months:N starts at the month boundary N-1
		// months back, so a comparison shift lands on whole months.
		{RelativeDate("last_n_months:6"), "2026-01-01T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelativeDate("last_n_months:1"), "2026-06-01T00:00:00Z", "2026-06-16T00:00:00Z"},
		// The canonical form carries the bounds' offset: Tehran is +03:30 in
		// June, so the window is [Jun 15 00:00 +03:30, Jun 16 00:00 +03:30).
	}
	for _, tc := range cases {
		from, to := boundsOf(t, tc.r, now)
		if from != tc.from || to != tc.to {
			t.Errorf("%s: bounds %s..%s, want %s..%s", tc.r, from, to, tc.from, tc.to)
		}
	}
	from, to := boundsOf(t, RelativeDate("last_n_days:7"), now.In(time.FixedZone("Tehran", 3*3600+1800)))
	if from != "2026-06-09T00:00:00+03:30" || to != "2026-06-16T00:00:00+03:30" {
		t.Errorf("bounds carry the workspace offset: %s..%s", from, to)
	}
}

func TestRollingWindowCanonicalization(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  any
	}{
		{"rolling days", map[string]any{"relative": "last_n_days", "n": float64(30)}, "last_n_days:30"},
		{"rolling months", map[string]any{"relative": "last_n_months", "n": float64(12)}, "last_n_months:12"},
		{"json int", map[string]any{"relative": "last_n_days", "n": 30}, "last_n_days:30"},
		{"fixed range untouched", map[string]any{"relative": "this_month"}, "this_month"},
	}
	for _, tc := range cases {
		got, err := normalizeValue(tc.value)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: normalized %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRollingWindowRejections(t *testing.T) {
	bad := []any{
		map[string]any{"relative": "last_n_days"},                      // no n
		map[string]any{"relative": "last_n_days", "n": float64(0)},     // zero
		map[string]any{"relative": "last_n_days", "n": float64(-5)},    // negative
		map[string]any{"relative": "last_n_days", "n": 2.5},            // fractional
		map[string]any{"relative": "last_n_days", "n": true},           // wrong type
		map[string]any{"relative": "last_n_days", "n": "30"},           // string
		map[string]any{"relative": "last_n_days", "n": float64(3651)},  // over the day cap
		map[string]any{"relative": "last_n_months", "n": float64(121)}, // over the month cap
		map[string]any{"relative": "last_n_days", "n": 30, "extra": 1}, // smuggled key
		map[string]any{"relative": "this_month", "n": 3},               // fixed range with an n
	}
	for _, v := range bad {
		if _, err := normalizeValue(v); err == nil {
			t.Errorf("normalizeValue(%v) must refuse", v)
		}
	}
	// Canonical strings out of range are refused at validation.
	for _, s := range []string{"last_n_days:0", "last_n_days:3651", "last_n_days:abc", "last_n_days", "last_n_months:121", "last_n_days:"} {
		if ValidRelative(RelativeDate(s)) {
			t.Errorf("ValidRelative(%q) must be false", s)
		}
	}
}

func TestRollingWindowPlansAndCompiles(t *testing.T) {
	f := shop()
	p, err := Plan(PlanInput{
		Spec: Spec{
			Model:    "orders",
			Measures: []string{"row_count"},
			Filters:  []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: map[string]any{"relative": "last_n_days", "n": float64(14)}}},
			Limit:    10,
		},
		Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.TimeOps) != 1 {
		t.Fatalf("the rolling range is a recorded time op: %+v", p.TimeOps)
	}
	op := p.TimeOps[0]
	if op.Range != RelativeDate("last_n_days:14") {
		t.Fatalf("canonical range in the plan: %+v", op)
	}
	if op.From != "2026-06-02T00:00:00Z" || op.To != "2026-06-16T00:00:00Z" {
		t.Fatalf("resolved bounds: %+v", op)
	}
	if _, err := Compile(p); err != nil {
		t.Fatalf("the plan must compile: %v", err)
	}
	// Same rolling range twice: one plan identity (the canonical form makes
	// {"relative": ...,"n": ...} and the plain canonical string equal).
	plain, err := Plan(PlanInput{
		Spec:      Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "last_n_days:14"}}, Limit: 10},
		Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf,
	})
	if err != nil {
		t.Fatal(err)
	}
	h1, _ := p.Hash()
	h2, _ := plain.Hash()
	if h1 != h2 {
		t.Fatal("the object form and the canonical form must be the same plan")
	}
}

func TestComparisonOverARollingWindow(t *testing.T) {
	f := shop()
	p, err := Plan(PlanInput{
		Spec: Spec{
			Model:    "orders",
			Measures: []string{"row_count"},
			Filters:  []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: map[string]any{"relative": "last_n_days", "n": float64(14)}}},
			Limit:    10,
			Compare:  &Comparison{Type: ComparePreviousPeriod},
		},
		Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Comparison == nil {
		t.Fatal("no comparison planned")
	}
	// Main: [Jun 2, Jun 16). Previous period: the 14 days before it.
	if p.Comparison.From != "2026-05-19T00:00:00Z" || p.Comparison.To != "2026-06-02T00:00:00Z" {
		t.Fatalf("rolling comparison bounds: %+v", p.Comparison)
	}
	sibling := p.ComparisonQuery()
	if _, err := Compile(sibling); err != nil {
		t.Fatalf("the sibling must compile: %v", err)
	}
}
