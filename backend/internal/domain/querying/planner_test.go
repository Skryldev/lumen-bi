package querying

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

// Every pipeline stage is exercised on its own: what it produces, and at
// least two ways it refuses. The join graph has its own suite in
// joins_test.go; the security context has its own in security_plan_test.go.

// ---- ParseQuerySpec ---------------------------------------------------------

func TestParseQuerySpec(t *testing.T) {
	raw := `{"model":"orders","measures":["total_cents_sum"],"dimensions":[{"name":"placed_at","grain":"month"}],` +
		`"filters":[{"field":"status","op":"in","value":["paid"]}],"sort":[{"field":"status","dir":"desc"}],` +
		`"limit":50,"join_paths":[{"to":"regions","via":["products","categories","regions"]}]}`
	spec, err := ParseQuerySpec([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "placed_at", Grain: "month"}},
		Filters: []FilterSpec{{Field: "status", Op: OpIn, Value: []any{"paid"}}}, Sort: []SortSpec{{Field: "status", Dir: SortDesc}},
		Limit: 50, JoinPaths: []JoinPathHint{{To: "regions", Via: []string{"products", "categories", "regions"}}}}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("\n got %+v\nwant %+v", spec, want)
	}
	for name, raw := range map[string]string{
		"unknown field":      `{"model":"orders","measures":["row_count"],"sql":"SELECT 1"}`,
		"second document":    `{"model":"orders","measures":["row_count"]} {"model":"x"}`,
		"wrong type":         `{"model":"orders","measures":"row_count"}`,
		"not json":           `model=orders&measures=row_count`,
		"an array":           `[{"model":"orders"}]`,
		"limit not a number": `{"model":"orders","measures":["row_count"],"limit":"10"}`,
	} {
		_, err := ParseQuerySpec([]byte(raw))
		if code, ok := AsPlanCode(err); !ok || code != CodeInvalidSpec {
			t.Errorf("%s: want INVALID_SPEC, got %v", name, err)
		}
	}
}

// ---- NormalizeQuerySpec -----------------------------------------------------

func TestNormalizeQuerySpec(t *testing.T) {
	got, err := NormalizeQuerySpec(Spec{
		Model:      " orders ",
		Measures:   []string{" b ", "a", "b", ""},
		Dimensions: []DimensionSpec{{Name: "status"}, {Name: "status"}, {Name: "placed_at", Grain: " none "}, {Name: "placed_at", Grain: "none"}},
		Filters: []FilterSpec{
			{Field: "status", Op: OpEq, Value: "x"},
			{Field: "placed_at", Op: OpRelative, Value: map[string]any{"relative": "today"}},
			{Field: "amount", Op: OpGt, Value: 3},
			{Field: "status", Op: OpEq, Value: "x"},
		},
		Sort:      []SortSpec{{Field: "status", Dir: ""}, {Field: "status", Dir: SortDesc}},
		JoinPaths: []JoinPathHint{{To: "regions", Via: []string{" products "}}, {To: "categories", Via: []string{"products", "categories"}}, {To: "regions", Via: []string{"x"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Spec{
		Model:      "orders",
		Measures:   []string{"b", "a"},
		Dimensions: []DimensionSpec{{Name: "status"}, {Name: "placed_at"}},
		Filters: []FilterSpec{
			{Field: "amount", Op: OpGt, Value: float64(3)},
			{Field: "placed_at", Op: OpRelative, Value: "today"},
			{Field: "status", Op: OpEq, Value: "x"},
		},
		Sort:      []SortSpec{{Field: "status", Dir: SortAsc}},
		JoinPaths: []JoinPathHint{{To: "categories", Via: []string{"products", "categories"}}, {To: "regions", Via: []string{"products"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\n got %+v\nwant %+v", got, want)
	}
	for name, spec := range map[string]Spec{
		"negative limit":       {Model: "orders", Measures: []string{"row_count"}, Limit: -1},
		"empty dimension name": {Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "  "}}},
		"empty sort field":     {Model: "orders", Measures: []string{"row_count"}, Sort: []SortSpec{{Field: ""}}},
		"object value":         {Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "status", Op: OpEq, Value: map[string]any{"x": 1}}}},
	} {
		if _, err := NormalizeQuerySpec(spec); codeOf(err) != CodeInvalidSpec {
			t.Errorf("%s: want INVALID_SPEC, got %v", name, err)
		}
	}
}

// codeOf is the code carried by err, or "-" when err is not typed.
func codeOf(err error) ErrorCode {
	code, ok := AsPlanCode(err)
	if !ok {
		return "-"
	}
	return code
}

// ---- ValidateQuerySpec ------------------------------------------------------

func TestValidateQuerySpec(t *testing.T) {
	ok := Spec{Model: "orders", Measures: []string{"a.b", "c"}, Dimensions: []DimensionSpec{{Name: "d", Grain: "day"}},
		Filters: []FilterSpec{{Field: "d", Op: OpBetween, Value: []any{"2026-01-01", "2026-01-31"}}},
		Sort:    []SortSpec{{Field: "d", Dir: SortAsc}}, JoinPaths: []JoinPathHint{{To: "x", Via: []string{"y#z"}}}}
	if err := ValidateQuerySpec(ok); err != nil {
		t.Fatalf("a well-formed spec must pass: %v", err)
	}
	cases := []struct {
		name string
		spec Spec
		loc  string
	}{
		{"no model", Spec{Measures: []string{"a"}}, "model"},
		{"nothing selected", Spec{Model: "orders"}, "measures"},
		{"bad measure ref", Spec{Model: "orders", Measures: []string{"a.b.c"}}, "measures"},
		{"bad dimension ref", Spec{Model: "orders", Measures: []string{"a"}, Dimensions: []DimensionSpec{{Name: "a b"}}}, "dimensions"},
		{"bad grain", Spec{Model: "orders", Measures: []string{"a"}, Dimensions: []DimensionSpec{{Name: "d", Grain: "fortnight"}}}, "dimensions"},
		{"bad filter field", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d;", Op: OpEq, Value: "x"}}}, "filters[0]"},
		{"unknown operator", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: FilterOp("like"), Value: "x"}}}, "filters[0]"},
		{"eq without value", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpEq}}}, "filters[0]"},
		{"in with a scalar", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpIn, Value: "x"}}}, "filters[0]"},
		{"in with a nested list", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpIn, Value: []any{[]any{"x"}}}}}, "filters[0]"},
		{"relative without a range", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpRelative}}}, "filters[0]"},
		{"unknown relative range", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpRelative, Value: "last_fortnight"}}}, "filters[0]"},
		{"between with one bound", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpBetween, Value: []any{"2026-01-01"}}}}, "filters[0]"},
		{"between with a non-time bound", Spec{Model: "orders", Measures: []string{"a"}, Filters: []FilterSpec{{Field: "d", Op: OpBetween, Value: []any{"2026-01-01", "soon"}}}}, "filters[0]"},
		{"bad sort field", Spec{Model: "orders", Measures: []string{"a"}, Sort: []SortSpec{{Field: "a;b"}}}, "sort[0]"},
		{"bad sort direction", Spec{Model: "orders", Measures: []string{"a"}, Sort: []SortSpec{{Field: "a", Dir: SortDir("up")}}}, "sort[0]"},
		{"join path without hops", Spec{Model: "orders", Measures: []string{"a"}, JoinPaths: []JoinPathHint{{To: "x"}}}, "join_paths"},
		{"join path with a bad model", Spec{Model: "orders", Measures: []string{"a"}, JoinPaths: []JoinPathHint{{To: "x", Via: []string{"x; DROP"}}}}, "join_paths"},
		{"too many measures", tooMany(func(s *Spec) { s.Measures = repeat("m", maxSpecMeasures+1) }), "measures"},
		{"too many dimensions", tooMany(func(s *Spec) { s.Dimensions = make([]DimensionSpec, maxSpecDimensions+1) }), "dimensions"},
		{"too many filters", tooMany(func(s *Spec) {
			s.Filters = make([]FilterSpec, maxSpecFilters+1)
			for i := range s.Filters {
				s.Filters[i] = FilterSpec{Field: "d", Op: OpEq, Value: float64(i)}
			}
		}), "filters"},
		{"too many sort keys", tooMany(func(s *Spec) { s.Sort = make([]SortSpec, maxSpecSorts+1) }), "sort"},
		{"too many join paths", tooMany(func(s *Spec) { s.JoinPaths = make([]JoinPathHint, maxSpecJoinPaths+1) }), "join_paths"},
		{"join path too long", tooMany(func(s *Spec) {
			s.JoinPaths = []JoinPathHint{{To: "x", Via: repeat("y", maxSpecPathLength+1)}}
		}), "join_paths"},
	}
	for _, tc := range cases {
		err := ValidateQuerySpec(tc.spec)
		if codeOf(err) != CodeInvalidSpec {
			t.Errorf("%s: want INVALID_SPEC, got %v", tc.name, err)
			continue
		}
		var pe *PlanError
		if !errors.As(err, &pe) || detailOf(pe, "loc") != tc.loc {
			t.Errorf("%s: the offending part %q must be named, got %v", tc.name, tc.loc, pe.Details)
		}
	}
}

func tooMany(f func(*Spec)) Spec {
	s := Spec{Model: "orders", Measures: []string{"a"}}
	f(&s)
	return s
}

func repeat(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = prefix
	}
	return out
}

// ---- ResolvePrincipal / ResolveAuthorization --------------------------------

func TestResolvePrincipal(t *testing.T) {
	for _, role := range []string{"admin", "editor", "viewer"} {
		p := Principal{ID: "8C9E4F2A-1B3D-4E5F-9A7B-0C1D2E3F4A5B", Role: role}
		actor, err := ResolvePrincipal(p)
		if err != nil || actor.ID != p.ID || string(actor.Role) != role {
			t.Fatalf("%s: %v %+v", role, err, actor)
		}
	}
	for name, p := range map[string]Principal{
		"anonymous":    {Role: "admin"},
		"not a uuid":   {ID: "1", Role: "admin"},
		"short":        {ID: "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5", Role: "admin"},
		"non-hex":      {ID: "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5g", Role: "admin"},
		"unknown role": {ID: testPrincipal.ID, Role: "superadmin"},
		"no role":      {ID: testPrincipal.ID},
		"sql in role":  {ID: testPrincipal.ID, Role: "admin' OR 1=1 --"},
	} {
		if _, err := ResolvePrincipal(p); codeOf(err) != CodeForbidden {
			t.Errorf("%s: want FORBIDDEN, got %v", name, err)
		}
	}
}

func TestResolveAuthorization(t *testing.T) {
	actor := authz.Actor{ID: testPrincipal.ID, Role: authz.RoleViewer}
	for _, role := range []authz.Role{authz.RoleAdmin, authz.RoleEditor, authz.RoleViewer} {
		auth, err := ResolveAuthorization(authz.Actor{ID: actor.ID, Role: role}, nil)
		if err != nil || auth.PolicyVersion != "" || auth.Rows != nil || auth.Hidden != nil {
			t.Fatalf("%s: no policies must mean no restrictions: %v %+v", role, err, auth)
		}
	}
	auth, err := ResolveAuthorization(actor, &SecurityContext{PolicyVersion: "p-7",
		Rows:   []RowRule{{Field: "status", Op: OpEq, Value: "paid"}},
		Hidden: []string{"orders.total_cents_sum", "customers.country"}})
	if err != nil || auth.PolicyVersion != "p-7" || len(auth.Rows) != 1 || auth.Hidden[0] != "customers.country" {
		t.Fatalf("%v %+v", err, auth)
	}
	for name, in := range map[string]struct {
		actor    authz.Actor
		security *SecurityContext
	}{
		"role cannot run queries": {authz.Actor{ID: actor.ID, Role: authz.Role("auditor")}, nil},
		"zero actor":              {authz.Actor{}, nil},
		"rules without version":   {actor, &SecurityContext{Rows: []RowRule{{Field: "status", Op: OpEq, Value: "paid"}}}},
		"hidden without version":  {actor, &SecurityContext{Hidden: []string{"orders.status"}}},
	} {
		if _, err := ResolveAuthorization(in.actor, in.security); codeOf(err) != CodeForbidden {
			t.Errorf("%s: want FORBIDDEN, got %v", name, err)
		}
	}
}

// ---- ResolveSemantic --------------------------------------------------------

func TestResolveSemantic(t *testing.T) {
	f := shop()
	f.dims[0].Hidden = true
	hiddenKey := "orders." + f.dims[0].Name
	layer, err := ResolveSemantic("orders", f.layer())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := layer.fields[hiddenKey]; ok {
		t.Fatalf("hidden field %s must not be part of the layer", hiddenKey)
	}
	if got := layer.ModelNames(); !reflect.DeepEqual(got, []string{"categories", "customers", "orders", "products", "regions"}) {
		t.Fatalf("models must be sorted: %v", got)
	}
	// Relationships of a model outside the version are dropped.
	g := newFixture()
	g.model("orders", map[string]semantic.FieldType{"x_id": semantic.FieldNumber})
	g.joins = []semantic.Join{{ID: "j1", ModelID: g.modelID("orders"), ToModelID: "m-gone", Type: "left", Cardinality: CardManyToOne, FromColumn: "x_id", ToColumn: "id"}}
	l, err := ResolveSemantic("orders", g.layer())
	if err != nil || len(l.joins) != 0 {
		t.Fatalf("%v %+v", err, l.joins)
	}
	type broken struct {
		base  string
		build func(l SemanticLayer) SemanticLayer
		want  ErrorCode
	}
	first := func(f func(m *semantic.Model)) func(SemanticLayer) SemanticLayer {
		return func(l SemanticLayer) SemanticLayer { f(&l.Models[0]); return l }
	}
	for _, tc := range []broken{
		{"orders", func(l SemanticLayer) SemanticLayer { l.Models = nil; return l }, CodeUnknownModel},
		{"nope", func(l SemanticLayer) SemanticLayer { return l }, CodeUnknownModel},
		{"orders", func(l SemanticLayer) SemanticLayer { l.Models = append(l.Models, l.Models[0]); return l }, CodeInvalidLayer},
		{"orders", first(func(m *semantic.Model) { m.Name = "or ders" }), CodeInvalidLayer},
		{"orders", first(func(m *semantic.Model) { m.TableName = "orders; DROP TABLE orders" }), CodeInvalidLayer},
		{"orders", first(func(m *semantic.Model) { m.TableSchema = "a\"b" }), CodeInvalidLayer},
		{"orders", func(l SemanticLayer) SemanticLayer {
			l.Measures = append(l.Measures, semantic.Measure{ID: "x", ModelID: l.Dimensions[0].ModelID, Name: l.Dimensions[0].Name, Agg: semantic.AggCount})
			return l
		}, CodeInvalidLayer},
		{"orders", func(l SemanticLayer) SemanticLayer { l.Dimensions[0].Column = "status --"; return l }, CodeInvalidLayer},
		{"orders", func(l SemanticLayer) SemanticLayer { l.Dimensions[0].Type = semantic.FieldType("json"); return l }, CodeInvalidLayer},
		{"orders", func(l SemanticLayer) SemanticLayer {
			l.Measures[0].Agg, l.Measures[0].Derived, l.Measures[0].Column = semantic.AggSum, "row_count + 1", "x"
			return l
		}, CodeInvalidExpression},
		{"orders", func(l SemanticLayer) SemanticLayer {
			l.Measures[0].Agg, l.Measures[0].Derived = "", "row_count +"
			return l
		}, CodeInvalidExpression},
	} {
		_, err := ResolveSemantic(tc.base, tc.build(shop().layer()))
		if codeOf(err) != tc.want {
			t.Errorf("base %q: want %s, got %v", tc.base, tc.want, err)
		}
	}
}

// ---- ResolveSemanticFields --------------------------------------------------

func TestResolveSemanticFields(t *testing.T) {
	f := shop()
	layer, _ := ResolveSemantic("orders", f.layer())
	fields, err := ResolveSemanticFields(Spec{Model: "orders", Measures: []string{"total_cents_sum", "customers.row_count"}, Dimensions: []DimensionSpec{{Name: "status"}, {Name: "country"}}}, layer)
	if err != nil {
		t.Fatal(err)
	}
	// A bare name resolves on the base model first, else when unique.
	if fields.Dimensions[0].Field.Key() != "orders.status" || fields.Dimensions[1].Field.Key() != "customers.country" {
		t.Fatalf("%+v", fields.Dimensions)
	}
	if !reflect.DeepEqual(fields.MeasureRefs, []string{"orders.total_cents_sum", "customers.row_count"}) {
		t.Fatalf("%v", fields.MeasureRefs)
	}
	for name, spec := range map[string]Spec{
		"a measure as dimension":  {Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "total_cents_sum"}}},
		"a dimension as measure":  {Model: "orders", Measures: []string{"status"}},
		"grain on a non-time":     {Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "status", Grain: "day"}}},
		"ambiguous bare name":     {Model: "orders", Measures: []string{"name"}},
		"unknown qualified field": {Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "orders.nope"}}},
		"unknown bare field":      {Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "nope"}}},
	} {
		_, err := ResolveSemanticFields(spec, layer)
		code := codeOf(err)
		switch name {
		case "a measure as dimension", "a dimension as measure":
			if code != CodeUnknownField {
				t.Errorf("%s: want UNKNOWN_FIELD, got %v", name, err)
			}
		case "grain on a non-time":
			if code != CodeInvalidSpec {
				t.Errorf("%s: want INVALID_SPEC, got %v", name, err)
			}
		default:
			if code != CodeUnknownField {
				t.Errorf("%s: want UNKNOWN_FIELD, got %v", name, err)
			}
		}
	}
	// An unknown measure name may still be a registry metric; it is this
	// stage that defers it, and ResolveMetricDependencies that reports it.
	if refs, err := ResolveSemanticFields(Spec{Model: "orders", Measures: []string{"ghost"}}, layer); err != nil || !reflect.DeepEqual(refs.MeasureRefs, []string{"ghost"}) {
		t.Fatalf("%v %v", err, refs.MeasureRefs)
	}
	var pe *PlanError
	_, err = ResolveSemanticFields(Spec{Model: "orders", Measures: []string{"name"}}, layer)
	if !errors.As(err, &pe) || detailOf(pe, "candidates") == nil {
		t.Fatalf("an ambiguous name must list its candidates: %v", err)
	}
}

// ---- ResolveMetricDependencies ----------------------------------------------

func TestResolveMetricDependencies(t *testing.T) {
	f := shop()
	f.derived("orders", "aov", "total_cents_sum / row_count")
	f.derived("orders", "aov_doubled", "aov * 2")
	f.derived("orders", "combined", "distinct_customers + 0.5")
	f.sum("customers", "credit_sum", "id")
	layer, _ := ResolveSemantic("orders", f.layer())
	catalog := map[string]MetricDefinition{
		"take_rate":    {Name: "take_rate", Formula: "aov / 100", Model: "orders"},
		"share":        {Name: "share", Formula: "take_rate * total_cents_sum", Model: "orders"},
		"cross":        {Name: "cross", Formula: "credit_sum / row_count", Model: "customers"},
		"twin":         {Name: "twin", Formula: "twin + 1"},
		"aov_cycle":    {Name: "aov_cycle", Formula: "back + 1"},
		"back":         {Name: "back", Formula: "aov_cycle + 1"},
		"to_dimension": {Name: "to_dimension", Formula: "status + 1"},
		"to_nothing":   {Name: "to_nothing", Formula: "ghost + 1"},
		"empty":        {Name: "empty", Formula: " "},
		"broken":       {Name: "broken", Formula: "aov +"},
	}
	nodes, err := ResolveMetricDependencies([]string{"total_cents_sum", "aov_doubled", "share", "cross"}, layer, catalog)
	if err != nil {
		t.Fatal(err)
	}
	// leaves: COUNT(*) on orders and SUM on orders; derived: aov inlined.
	if nodes[0].Agg != "sum" || nodes[0].Field.Key() != "orders.total_cents_sum" || nodes[0].Format != "" {
		t.Fatalf("plain aggregate: %+v", nodes[0])
	}
	if nodes[1].Derived == nil || nodes[1].Derived.Kind != ExprMul || nodes[1].Derived.X.Kind != ExprDiv || nodes[1].Label != "orders.aov_doubled" {
		t.Fatalf("a derived child must be inlined: %+v", nodes[1])
	}
	// share = take_rate * total_cents_sum = (aov / 100) * sum
	if nodes[2].Derived.Kind != ExprMul || nodes[2].Derived.X.Kind != ExprDiv || nodes[2].Derived.Y.Kind != ExprAgg || nodes[2].Label != "orders.share" {
		t.Fatalf("a metric over a metric over a measure: %+v", nodes[2])
	}
	// cross is a metric of customers: its bare `row_count` is customers.row_count.
	var leaves []string
	walkLeaves(nodes[3].Derived, &leaves)
	if !reflect.DeepEqual(leaves, []string{"customers.credit_sum", "customers.row_count"}) {
		t.Fatalf("a formula resolves names on its own model first: %v", leaves)
	}
	for name, requested := range map[string][]string{
		"a formula over a dimension":    {"to_dimension"},
		"a formula over nothing":        {"to_nothing"},
		"a metric without a formula":    {"empty"},
		"a formula that does not parse": {"broken"},
		"a metric cycle":                {"twin"},
		"a measure cycle":               {"aov_cycle"},
		"an unknown name":               {"ghost"},
	} {
		_, err := ResolveMetricDependencies(requested, layer, catalog)
		want := map[string]ErrorCode{
			"a formula over a dimension": CodeIncompatibleAgg, "a formula over nothing": CodeUnknownField,
			"a metric without a formula": CodeInvalidExpression, "a formula that does not parse": CodeInvalidExpression,
			"a metric cycle": CodeMetricCycle, "a measure cycle": CodeMetricCycle, "an unknown name": CodeUnknownField,
		}[name]
		if codeOf(err) != want {
			t.Errorf("%s: want %s, got %v", name, want, err)
		}
	}
}

func walkLeaves(e *Expr, out *[]string) {
	if e == nil {
		return
	}
	if e.Kind == ExprAgg {
		*out = append(*out, e.Agg.Field.Key())
		return
	}
	walkLeaves(e.X, out)
	walkLeaves(e.Y, out)
}

// ---- ResolveJoinGraph -------------------------------------------------------

func TestResolveJoinGraphDecoratesTables(t *testing.T) {
	f := shop()
	f.models[1].TableSchema = "sales" // customers
	layer, _ := ResolveSemantic("orders", f.layer())
	set, err := ResolveJoinGraph(layer, []string{"customers"}, nil)
	if err != nil || len(set.Steps) != 1 || set.Steps[0].ToSchema != "sales" || set.Steps[0].ToTable != "customers" {
		t.Fatalf("%v %+v", err, set)
	}
	q, _ := compile(t, f, Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "country"}}, Limit: 10})
	if !strings.Contains(q.SQL, `LEFT JOIN "sales"."customers" AS "customers" ON "orders"."customer_id" = "customers"."id"`) {
		t.Fatalf("the physical table of a joined model must be used: %s", q.SQL)
	}
	if _, err := ResolveJoinGraph(layer, []string{"customers"}, map[string][]string{"nope": {"customers"}}); codeOf(err) != CodeInvalidJoinHint {
		t.Fatalf("a hint for an unreferenced model must be refused: %v", err)
	}
}

// ---- ValidateComplexityBudget -----------------------------------------------

func TestValidateComplexityBudget(t *testing.T) {
	p, err := plan(t, shop(), Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "country"}}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateComplexityBudget(p.Clone(), Budget{}); err != nil {
		t.Fatal(err)
	}
	// 1 join (3) + 1 group-by (2) + 1 measure (1) = 6 points.
	if p.Complexity != (Complexity{Joins: 1, Filters: 0, GroupBys: 1, Measures: 1, Sorts: 0, Points: 6}) {
		t.Fatalf("complexity: %+v", p.Complexity)
	}
	one := func(f func(b *Budget)) Budget {
		b := DefaultBudget()
		f(&b)
		return b
	}
	for name, tc := range map[string]struct {
		budget Budget
		which  string
	}{
		"joins":     {one(func(b *Budget) { b.MaxJoins = 0 }), "joins"},
		"group_bys": {one(func(b *Budget) { b.MaxGroupBys = 0 }), "group_bys"},
		"measures":  {one(func(b *Budget) { b.MaxMeasures = 0 }), "measures"},
		"points":    {one(func(b *Budget) { b.MaxPoints = 5 }), "points"},
		"row_limit": {one(func(b *Budget) { b.MaxRowLimit = 9 }), "row_limit"},
	} {
		err := ValidateComplexityBudget(p.Clone(), tc.budget)
		if code, _ := AsPlanCode(err); code != CodeBudgetExceeded || detailOf(errPlan(err), "which") != tc.which {
			t.Errorf("%s: want BUDGET_EXCEEDED on %s, got %v", name, tc.which, err)
			continue
		}
		if detailOf(errPlan(err), "current") == nil || detailOf(errPlan(err), "limit") == nil {
			t.Errorf("%s: the current value and the limit must be named: %v", name, err)
		}
	}
	for name, b := range map[string]Budget{
		"negative":       one(func(b *Budget) { b.MaxJoins = -1 }),
		"too small":      one(func(b *Budget) { b.MaxPoints = 0 }),
		"bad rows":       one(func(b *Budget) { b.MaxRowLimit = -5 }),
		"absurdly large": one(func(b *Budget) { b.MaxRowLimit = 1000001 }),
	} {
		if err := ValidateComplexityBudget(p.Clone(), b); codeOf(err) != CodeInvalidSpec {
			t.Errorf("%s: want INVALID_SPEC, got %v", name, err)
		}
	}
	// Zero is a real, configurable limit — an administrator can switch a
	// dimension off entirely.
	zero := 0
	resolved, err := BudgetOverrides{MaxJoins: &zero, MaxSorts: &zero}.Resolve()
	if err != nil || resolved.MaxJoins != 0 || resolved.MaxSorts != 0 || resolved.MaxFilters != DefaultBudget().MaxFilters {
		t.Fatalf("%v %+v", err, resolved)
	}
	back := resolved.Overrides()
	if back.MaxJoins == nil || *back.MaxJoins != 0 || back.MaxFilters != nil {
		t.Fatalf("overrides round trip: %+v", back)
	}
	bad := -1
	if _, err := (BudgetOverrides{MaxRowLimit: &bad}).Resolve(); codeOf(err) != CodeInvalidSpec {
		t.Fatalf("a bad override must be refused: %v", err)
	}
}

func errPlan(err error) *PlanError {
	var pe *PlanError
	errors.As(err, &pe)
	return pe
}

// ---- OptimizeLogicalPlan ----------------------------------------------------

func TestOptimizeLogicalPlan(t *testing.T) {
	f := shop()
	// Every hop of a three-hop chain is used, directly or as a passage.
	p, err := plan(t, f, Spec{Model: "orders", Measures: []string{"distinct_customers"}, Dimensions: []DimensionSpec{{Name: "regions.name"}}, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Joins) != 3 {
		t.Fatalf("no hop may be pruned: %+v", p.Joins)
	}
	before, _ := p.CanonicalJSON()
	if err := OptimizeLogicalPlan(p); err != nil {
		t.Fatal(err)
	}
	after, _ := p.CanonicalJSON()
	if string(before) != string(after) {
		t.Fatalf("optimizing an optimized plan must change nothing:\n%s\n%s", before, after)
	}

	// A hop nothing uses is pruned.
	p, _ = plan(t, f, Spec{Model: "orders", Measures: []string{"distinct_customers"}, Limit: 5})
	p.Joins = append(p.Joins, JoinStep{Edge: JoinEdge{ID: "extra", Type: "left", Cardinality: CardManyToOne, FromColumn: "customer_id", ToColumn: "id"}, FromModel: "orders", ToModel: "customers", Cardinality: CardManyToOne, ToTable: "customers"})
	if err := OptimizeLogicalPlan(p); err != nil || len(p.Joins) != 0 {
		t.Fatalf("%v %+v", err, p.Joins)
	}
	found := false
	for _, d := range p.Diagnostics {
		if d.Code == "join_pruned" && strings.Contains(d.Message, "customers") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a pruned hop must be reported: %+v", p.Diagnostics)
	}

	for name, mutate := range map[string]func(p *LogicalQueryPlan){
		"hop from an unjoined model": func(p *LogicalQueryPlan) { p.Joins[0].FromModel = "regions" },
		"model joined twice":         func(p *LogicalQueryPlan) { p.Joins = append(p.Joins, p.Joins[0]) },
		"nothing to select":          func(p *LogicalQueryPlan) { p.Dimensions, p.Measures = nil, nil },
	} {
		p, _ := plan(t, f, Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Dimensions: []DimensionSpec{{Name: "country"}}, Limit: 5})
		mutate(p)
		if err := OptimizeLogicalPlan(p); !IsPlanError(err) {
			t.Errorf("%s: want a typed error, got %v", name, err)
		}
	}
}
