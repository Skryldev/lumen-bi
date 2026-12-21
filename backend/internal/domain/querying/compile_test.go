package querying

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The first tests in this file were the compiler's regression guard before
// the planner existed. The SQL they pin must stay byte-identical: rewriting
// the planner may not change what a single-hop query compiles to.

func TestCompileSimpleAggregate(t *testing.T) {
	q, _ := compile(t, shop(), Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "status"}}, Limit: 100})
	want := `SELECT "orders"."status" AS "orders.status", SUM("orders"."total_cents") AS "orders.total_cents_sum"` +
		` FROM "orders" GROUP BY "orders"."status" LIMIT 100`
	if q.SQL != want {
		t.Fatalf("sql mismatch:\n got: %s\nwant: %s", q.SQL, want)
	}
	if len(q.Params) != 0 {
		t.Fatalf("expected no params, got %v", q.Params)
	}
}

func TestCompileTimeGrainAndJoin(t *testing.T) {
	spec := Spec{
		Model:      "orders",
		Measures:   []string{"total_cents_sum"},
		Dimensions: []DimensionSpec{{Name: "placed_at", Grain: "month"}, {Name: "customers.country"}},
		Filters:    []FilterSpec{{Field: "status", Op: OpIn, Value: []any{"paid", "shipped"}}},
		Sort:       []SortSpec{{Field: "placed_at", Dir: "desc"}},
		Limit:      500,
	}
	q, _ := compile(t, shop(), spec)
	for _, want := range []string{
		`date_trunc('month', "orders"."placed_at")`,
		`LEFT JOIN "customers" AS "customers" ON "orders"."customer_id" = "customers"."id"`,
		`"orders"."status" IN ($1, $2)`,
		`GROUP BY date_trunc('month', "orders"."placed_at"), "customers"."country"`,
		`ORDER BY "orders.placed_at@month" DESC LIMIT 500`,
	} {
		if !strings.Contains(q.SQL, want) {
			t.Fatalf("sql missing %q:\n%s", want, q.SQL)
		}
	}
	if len(q.Params) != 2 || q.Params[0] != "paid" || q.Params[1] != "shipped" {
		t.Fatalf("params: %v", q.Params)
	}
}

func TestCompileDerivedMeasureNullIf(t *testing.T) {
	f := shop()
	f.derived("orders", "avg_order_value", "total_cents_sum / row_count")
	q, _ := compile(t, f, Spec{Model: "orders", Measures: []string{"avg_order_value"}, Limit: 10})
	want := `SELECT (SUM("orders"."total_cents") / NULLIF(COUNT(*), 0)) AS "orders.avg_order_value" FROM "orders" LIMIT 10`
	if q.SQL != want {
		t.Fatalf("derived with NULLIF guard missing:\n got %s\nwant %s", q.SQL, want)
	}
}

func TestFanOutGuardBlocksOneToOneMany(t *testing.T) {
	f := shop()
	// products is joined one_to_many from orders: summing over the product
	// path would duplicate order rows.
	_, err := plan(t, f, Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "products.name"}}, Limit: 10})
	pe := wantCode(t, err, CodeFanOut)
	if !strings.Contains(pe.Message, "one_to_many") {
		t.Fatalf("fan-out guard must name the cause, got %v", err)
	}
	// count_distinct is immune
	if _, p := compile(t, f, Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "products.name"}}, Limit: 10}); len(p.Joins) != 1 {
		t.Fatalf("count_distinct must keep the hop: %+v", p.Joins)
	}
}

func TestInjectionAttemptsNeutralized(t *testing.T) {
	f := shop()
	badFields := []string{
		`status"; DROP TABLE users; --`,
		`status WHERE 1=1`,
		`orders) AS x; DROP TABLE x; --`,
		`stk --`,
		`orders.status.x`,
		`status'`,
		`статус`,
		"sta`tus",
		`status/*x*/`,
		`$1`,
		strings.Repeat("a", 129),
	}
	for _, field := range badFields {
		for _, spec := range []Spec{
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: field}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count", field}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: field, Op: OpEq, Value: "x"}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "status"}}, Sort: []SortSpec{{Field: field}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: field, Grain: "day"}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 10, JoinPaths: []JoinPathHint{{To: "regions", Via: []string{field}}}},
		} {
			_, err := plan(t, f, spec)
			if err == nil {
				t.Errorf("%q must be rejected in %#v", field, spec)
				continue
			}
			if !IsPlanError(err) {
				t.Errorf("%q: the rejection must be a typed planning error, got %T", field, err)
			}
		}
	}
	// Hostile model names, operators, grains and ranges.
	for _, spec := range []Spec{
		{Model: "users; DROP TABLE users", Measures: []string{"row_count"}, Limit: 10},
		{Model: "ORDERS", Measures: []string{"row_count"}, Limit: 10},
		{Model: "orders\", \"orders", Measures: []string{"row_count"}, Limit: 10},
		{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "status", Op: FilterOp("= 1 OR 1"), Value: "x"}}, Limit: 10},
		{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "placed_at", Grain: "day'); DROP TABLE orders; --"}}, Limit: 10},
		{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "yesterday' OR '1'='1"}}, Limit: 10},
		{Model: "orders", Measures: []string{"row_count"}, Limit: 10, JoinPaths: []JoinPathHint{{To: "regions", Via: []string{"products#x\") OR 1=1 --"}}}},
	} {
		_, err := plan(t, f, spec)
		if err == nil || !IsPlanError(err) {
			t.Errorf("%#v must be rejected with a typed error, got %v", spec, err)
		}
	}

	// Value injection is impossible structurally: values are bound, never interpolated.
	hostile := "x'; DROP TABLE users; --"
	q, _ := compile(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "status", Op: OpEq, Value: hostile}}, Limit: 10})
	if strings.Contains(q.SQL, "DROP") {
		t.Fatal("value must never appear in SQL text")
	}
	if len(q.Params) != 1 || q.Params[0] != hostile {
		t.Fatalf("value must be bound: %v", q.Params)
	}
	for _, op := range []FilterOp{OpIn, OpNotIn, OpContains, OpStartsWith, OpGt, OpBefore, OpBetween} {
		spec := Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "status", Op: op, Value: []any{hostile, hostile}}}, Limit: 10}
		switch op {
		case OpContains, OpStartsWith:
			spec.Filters[0].Value = hostile
		case OpBefore:
			spec.Filters[0] = FilterSpec{Field: "placed_at", Op: op, Value: "2026-01-01T00:00:00Z"}
		case OpBetween:
			spec.Filters[0] = FilterSpec{Field: "placed_at", Op: op, Value: []any{"2026-01-01", "2026-01-31"}}
		case OpGt:
			spec.Filters[0] = FilterSpec{Field: "total_cents", Op: op, Value: 1.5}
		}
		if _, err := plan(t, f, spec); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		q, p := compile(t, f, spec)
		assertSQLWhitelisted(t, q.SQL)
		assertBoundValues(t, q, p)
	}
}

func TestBudgetEnforced(t *testing.T) {
	f := shop()
	_, err := plan(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10001})
	pe := wantCode(t, err, CodeBudgetExceeded)
	if detailOf(pe, "which") != "row_limit" || detailOf(pe, "limit") != 10000 || detailOf(pe, "current") != 10001 {
		t.Fatalf("the exceeded dimension, the current value and the limit must be named: %v", pe.Details)
	}

	many := Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}
	for i := 0; i < 21; i++ {
		many.Filters = append(many.Filters, FilterSpec{Field: "status", Op: OpEq, Value: fmt.Sprintf("s%d", i)})
	}
	_, err = plan(t, f, many)
	pe = wantCode(t, err, CodeBudgetExceeded)
	if detailOf(pe, "which") != "filters" || detailOf(pe, "current") != 21 {
		t.Fatalf("filters: %v", pe.Details)
	}

	// Identical filters are one filter after normalization.
	dupes := Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}
	for i := 0; i < 50; i++ {
		dupes.Filters = append(dupes.Filters, FilterSpec{Field: "status", Op: OpEq, Value: "x"})
	}
	if _, p := compile(t, f, dupes); len(p.Filters) != 1 {
		t.Fatalf("duplicate filters must collapse: %+v", p.Filters)
	}

	// A plan without a limit gets the maximum row limit.
	q, p := compile(t, f, Spec{Model: "orders", Measures: []string{"row_count"}})
	if p.Limit != DefaultBudget().MaxRowLimit || !strings.HasSuffix(q.SQL, " LIMIT 10000") {
		t.Fatalf("limit %d, sql %s", p.Limit, q.SQL)
	}
}

func TestRelativeFiltersResolveToParams(t *testing.T) {
	f := shop()
	spec := Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "last_7_days"}}, Limit: 10}
	q, p := compile(t, f, spec)
	if !strings.Contains(q.SQL, `>= $1`) || !strings.Contains(q.SQL, `< $2`) || strings.Contains(q.SQL, "<=") {
		t.Fatalf("a relative range is half-open [from, to): %s", q.SQL)
	}
	if len(q.Params) != 2 || q.Params[0] != "2026-06-09T00:00:00Z" || q.Params[1] != "2026-06-16T00:00:00Z" {
		t.Fatalf("relative range must bind the resolved bounds: %v", q.Params)
	}
	if len(p.TimeOps) != 1 || p.TimeOps[0].Range != RelLast7Days || p.TimeOps[0].AsOf != "2026-06-15T10:30:00Z" {
		t.Fatalf("the resolved range must be recorded for explain: %+v", p.TimeOps)
	}
}

func TestRelativeRanges(t *testing.T) {
	// 2026-06-15 is a Monday.
	cases := []struct {
		range_ RelativeDate
		from   string
		to     string
	}{
		{RelToday, "2026-06-15T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelYesterday, "2026-06-14T00:00:00Z", "2026-06-15T00:00:00Z"},
		{RelLast7Days, "2026-06-09T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelLast30Days, "2026-05-17T00:00:00Z", "2026-06-16T00:00:00Z"},
		{RelThisWeek, "2026-06-15T00:00:00Z", "2026-06-22T00:00:00Z"},
		{RelThisMonth, "2026-06-01T00:00:00Z", "2026-07-01T00:00:00Z"},
		{RelThisQuarter, "2026-04-01T00:00:00Z", "2026-07-01T00:00:00Z"},
		{RelLastQuarter, "2026-01-01T00:00:00Z", "2026-04-01T00:00:00Z"},
		{RelThisYear, "2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z"},
	}
	f := shop()
	for _, tc := range cases {
		q, _ := compile(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: string(tc.range_)}}, Limit: 10})
		if len(q.Params) != 2 || q.Params[0] != tc.from || q.Params[1] != tc.to {
			t.Errorf("%s: got %v, want [%s, %s)", tc.range_, q.Params, tc.from, tc.to)
		}
	}
}

func TestRelativeRangeUsesTheWorkspaceTimeZone(t *testing.T) {
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	f := shop()
	spec := Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpRelative, Value: "today"}}, Limit: 10}
	run := func(asOf time.Time) []any {
		p, err := Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: f.layer(), AsOf: asOf, Location: tehran})
		if err != nil {
			t.Fatal(err)
		}
		q, err := Compile(p)
		if err != nil {
			t.Fatal(err)
		}
		return q.Params
	}
	// 10:30 UTC is 14:00 in Tehran on the same day.
	if got := run(testAsOf); got[0] != "2026-06-15T00:00:00+03:30" || got[1] != "2026-06-16T00:00:00+03:30" {
		t.Fatalf("bounds must carry the zone offset: %v", got)
	}
	// 22:30 UTC is already the next day there.
	if got := run(testAsOf.Add(12 * time.Hour)); got[0] != "2026-06-16T00:00:00+03:30" {
		t.Fatalf("today is decided by the wall clock of the zone: %v", got)
	}
}

func TestBetweenBounds(t *testing.T) {
	f := shop()
	// A date-only upper bound means "through the end of that day".
	q, p := compile(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpBetween, Value: []any{"2026-06-01", "2026-06-15"}}}, Limit: 10})
	if len(q.Params) != 2 || q.Params[0] != "2026-06-01" || q.Params[1] != "2026-06-16" {
		t.Fatalf("date-only upper bound must be widened: %v", q.Params)
	}
	if !strings.Contains(q.SQL, `>= $1 AND "orders"."placed_at" < $2`) {
		t.Fatalf("sql: %s", q.SQL)
	}
	if len(p.TimeOps) != 1 || p.TimeOps[0].Op != OpBetween || p.TimeOps[0].To != "2026-06-16" {
		t.Fatalf("the widened bound must be recorded: %+v", p.TimeOps)
	}
	// Datetime bounds carry their instant and are left alone.
	q, p = compile(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "placed_at", Op: OpBetween, Value: []any{"2026-06-01T00:00:00Z", "2026-06-15T12:00:00Z"}}}, Limit: 10})
	if q.Params[1] != "2026-06-15T12:00:00Z" {
		t.Fatalf("datetime bounds must not be widened: %v", q.Params)
	}
	// Every user time range is recorded — widened or not — so a period
	// comparison has exactly one range to shift.
	if len(p.TimeOps) != 1 || p.TimeOps[0].From != "2026-06-01T00:00:00Z" || p.TimeOps[0].To != "2026-06-15T12:00:00Z" {
		t.Fatalf("the datetime range must be recorded: %+v", p.TimeOps)
	}
}

// TestCompileIsPure: compiling the same plan twice yields identical text.
func TestCompileIsPure(t *testing.T) {
	f := shop()
	spec := Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "regions.name"}, {Name: "placed_at", Grain: "week"}},
		Filters: []FilterSpec{{Field: "status", Op: OpIn, Value: []any{"paid"}}}, Limit: 7}
	p, err := plan(t, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	first, err := Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		again, err := Compile(p)
		if err != nil || again.SQL != first.SQL || fmt.Sprint(again.Params) != fmt.Sprint(first.Params) {
			t.Fatalf("compile is not pure: %v %s | %s", err, again.SQL, first.SQL)
		}
	}
	assertSQLWhitelisted(t, first.SQL)
	assertBoundValues(t, first, p)
}

// TestCompileRejectsBrokenPlans: the compiler's own invariants hold even
// for a plan nobody would plan.
func TestCompileRejectsBrokenPlans(t *testing.T) {
	f := shop()
	good, err := plan(t, f, Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	breakIt := map[string]func(p *LogicalQueryPlan){
		"hop from an unjoined model": func(p *LogicalQueryPlan) { p.Joins[0].FromModel = "regions" },
		"model joined twice":         func(p *LogicalQueryPlan) { p.Joins = append(p.Joins, p.Joins[0]) },
		"hostile table":              func(p *LogicalQueryPlan) { p.Scan.Table = "orders; DROP TABLE orders" },
		"hostile alias":              func(p *LogicalQueryPlan) { p.Joins[0].ToModel = "x\") OR 1=1 --" },
		"hostile on column":          func(p *LogicalQueryPlan) { p.Joins[0].Edge.FromColumn = "id = 1 OR 1" },
		"hostile output column":      func(p *LogicalQueryPlan) { p.Dimensions[0].Field.Column = "country\"; --" },
		"unselected sort key":        func(p *LogicalQueryPlan) { p.Sort = []SortNode{{Label: "nope"}} },
		"no limit":                   func(p *LogicalQueryPlan) { p.Limit = 0 },
		"no outputs":                 func(p *LogicalQueryPlan) { p.Dimensions, p.Measures = nil, nil },
		"other plan version":         func(p *LogicalQueryPlan) { p.PlanVersion = 99 },
	}
	for name, mutate := range breakIt {
		p := good.Clone()
		mutate(p)
		if _, err := Compile(p); err == nil || !IsPlanError(err) {
			t.Errorf("%s: must be refused with a typed error, got %v", name, err)
		}
	}
	// Two mutations are neutralized rather than refused. An unknown join
	// type can only degrade to LEFT…
	p := good.Clone()
	p.Joins[0].Edge.Type = "RIGHT; DROP TABLE x"
	q, err := Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.SQL, " LEFT JOIN ") || strings.Contains(q.SQL, "RIGHT") {
		t.Fatalf("an unknown join type must degrade to LEFT: %s", q.SQL)
	}
	assertSQLWhitelisted(t, q.SQL)
	// …and a label is always rendered as one quoted identifier.
	p = good.Clone()
	p.Measures[0].Label = "a\" ; DROP TABLE x; --\""
	q, err = Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.SQL, ` AS "a"" ; DROP TABLE x; --""" FROM "orders" `) {
		t.Fatalf("a label must be one quoted identifier: %s", q.SQL)
	}
}

// assertSQLWhitelisted fails unless every token of sql is one the compiler
// emits: no text can reach the statement other than validated identifiers,
// fixed keywords, grain literals, placeholders and numbers.
func assertSQLWhitelisted(t *testing.T, sql string) {
	t.Helper()
	s := sql
	ident := regexp.MustCompile(`"[A-Za-z0-9_.@]+"`)
	if n := strings.Count(s, `"`); n != 2*len(ident.FindAllString(s, -1)) {
		t.Fatalf("unbalanced or malformed quoting in %s", sql)
	}
	s = ident.ReplaceAllString(s, " ")
	for _, lit := range []string{`'hour'`, `'day'`, `'week'`, `'month'`, `'quarter'`, `'year'`, `'%'`} {
		s = strings.ReplaceAll(s, lit, " ")
	}
	if strings.Contains(s, `'`) {
		t.Fatalf("unexpected string literal in %s", sql)
	}
	s = regexp.MustCompile(`\$[0-9]+`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]+)?`).ReplaceAllString(s, " ")
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool {
		return strings.ContainsRune(" \t().,=<>+-*/|", r)
	}) {
		if !sqlKeywords[tok] {
			t.Fatalf("unexpected token %q in %s", tok, sql)
		}
	}
}

var sqlKeywords = map[string]bool{
	"SELECT": true, "AS": true, "FROM": true, "LEFT": true, "INNER": true, "JOIN": true, "ON": true,
	"WHERE": true, "AND": true, "IN": true, "NOT": true, "ILIKE": true, "IS": true, "NULL": true,
	"TRUE": true, "GROUP": true, "BY": true, "ORDER": true, "ASC": true, "DESC": true, "LIMIT": true,
	"COUNT": true, "SUM": true, "AVG": true, "MIN": true, "MAX": true, "DISTINCT": true,
	"date_trunc": true, "NULLIF": true, "Inf": true, "NaN": true,
}

// assertBoundValues checks that values travel as parameters: every
// placeholder is bound exactly once, in order, and no parameter is a
// composite value.
func assertBoundValues(t *testing.T, q CompiledQuery, p *LogicalQueryPlan) {
	t.Helper()
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\$([0-9]+)`).FindAllStringSubmatch(q.SQL, -1) {
		if seen[m[1]] {
			t.Fatalf("placeholder $%s is used twice: %s", m[1], q.SQL)
		}
		seen[m[1]] = true
	}
	if len(seen) != len(q.Params) {
		t.Fatalf("%d placeholders for %d params: %s", len(seen), len(q.Params), q.SQL)
	}
	for i := 1; i <= len(q.Params); i++ {
		if !seen[strconv.Itoa(i)] {
			t.Fatalf("param %d is never bound: %s", i, q.SQL)
		}
	}
	for _, v := range q.Params {
		switch v.(type) {
		case string, float64, bool:
		default:
			t.Fatalf("only scalars can be bound, got %#v", v)
		}
	}
	if p == nil {
		return
	}
	want := 0
	for _, f := range p.Filters {
		want += boundBy(f)
	}
	if p.Security != nil {
		for _, f := range p.Security.Predicates {
			want += boundBy(f)
		}
	}
	if want != len(q.Params) {
		t.Fatalf("plan binds %d values, query has %d", want, len(q.Params))
	}
}

func boundBy(f FilterNode) int {
	switch f.Op {
	case OpIsNull, OpNotNull, OpIsTrue, OpIsFalse:
		return 0
	case OpIn, OpNotIn, OpBetween, OpRelative:
		return len(f.Values)
	case OpContains, OpStartsWith:
		return 1
	default:
		return len(f.Values)
	}
}
