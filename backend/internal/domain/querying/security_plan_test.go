package querying

import (
	"reflect"
	"strings"
	"testing"
)

// Row-level and column-level policies are applied by the planner, from a
// SecurityContext the application layer resolves. A client can neither
// supply nor weaken them, and the compiler renders the plan and nothing else.

func policy(rows []RowRule, hidden []string) *SecurityContext {
	return &SecurityContext{PolicyVersion: "p-7", Rows: rows, Hidden: hidden}
}

func planWith(t *testing.T, f *fixture, spec Spec, sec *SecurityContext) (*LogicalQueryPlan, error) {
	t.Helper()
	return Plan(PlanInput{Spec: spec, Principal: testPrincipal, Semantic: f.layer(), AsOf: testAsOf, Security: sec})
}

func TestRowPolicyIsCompiledIntoEveryQuery(t *testing.T) {
	f := shop()
	sec := policy([]RowRule{
		{Field: "status", Op: OpIn, Value: []any{"paid", "shipped"}},
		{Field: "customers.country", Op: OpEq, Value: "IR"},
	}, nil)
	// The query does not mention customers; the policy forces the join its
	// field needs.
	spec := Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Limit: 10}
	p, err := planWith(t, f, spec, sec)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Joins) != 1 || p.Joins[0].ToModel != "customers" {
		t.Fatalf("a row policy on a joined model must add the join: %+v", p.Joins)
	}
	if p.Security == nil || p.Security.PolicyVersion != "p-7" || len(p.Security.Predicates) != 2 {
		t.Fatalf("%+v", p.Security)
	}
	for _, pred := range p.Security.Predicates {
		if pred.Source != "policy" {
			t.Fatalf("policy predicates must be marked as such: %+v", pred)
		}
	}
	if p.Restrictions == nil || p.Restrictions.PolicyVersion != "p-7" || len(p.Restrictions.Hidden) != 0 {
		t.Fatalf("the policy version must be recorded: %+v", p.Restrictions)
	}
	q, err := Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `SELECT SUM("orders"."total_cents") AS "orders.total_cents_sum" FROM "orders"` +
		` LEFT JOIN "customers" AS "customers" ON "orders"."customer_id" = "customers"."id"` +
		` WHERE "orders"."status" IN ($1, $2) AND "customers"."country" = $3 LIMIT 10`
	if q.SQL != want {
		t.Fatalf("\n got %s\nwant %s", q.SQL, want)
	}
	if len(q.Params) != 3 || q.Params[2] != "IR" {
		t.Fatalf("policy values must be bound: %v", q.Params)
	}
}

func TestUserFiltersNarrowButNeverWidenAPolicy(t *testing.T) {
	f := shop()
	sec := policy([]RowRule{{Field: "status", Op: OpIn, Value: []any{"paid"}}}, nil)
	base := Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}
	withUser := base
	withUser.Filters = []FilterSpec{{Field: "status", Op: OpEq, Value: "refunded"}}
	for _, spec := range []Spec{base, withUser} {
		p, err := planWith(t, f, spec, sec)
		if err != nil {
			t.Fatal(err)
		}
		q, err := Compile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(q.SQL, ` WHERE "orders"."status" IN ($1)`) && len(p.Filters) == 0 {
			t.Fatalf("the policy predicate must always be present: %s", q.SQL)
		}
	}
	p, _ := planWith(t, f, withUser, sec)
	q, _ := Compile(p)
	want := ` WHERE "orders"."status" = $1 AND "orders"."status" IN ($2) `
	if !strings.Contains(q.SQL, want) {
		t.Fatalf("the user filter is AND-ed with the policy: %s", q.SQL)
	}
	// A user filter naming the same field with the opposite intent cannot
	// cancel the policy: both predicates are kept.
	if len(p.Filters) != 1 || len(p.Security.Predicates) != 1 {
		t.Fatalf("%+v %+v", p.Filters, p.Security.Predicates)
	}
}

func TestPolicyRelativeRangeResolvesAtPlanTime(t *testing.T) {
	f := shop()
	sec := policy([]RowRule{{Field: "placed_at", Op: OpRelative, Value: "last_7_days"}}, nil)
	p, err := planWith(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}, sec)
	if err != nil {
		t.Fatal(err)
	}
	pred := p.Security.Predicates[0]
	if !reflect.DeepEqual(pred.Values, []any{"2026-06-09T00:00:00Z", "2026-06-16T00:00:00Z"}) {
		t.Fatalf("policy bounds: %v", pred.Values)
	}
	if len(p.TimeOps) != 1 || p.TimeOps[0].Field.Key() != "orders.placed_at" {
		t.Fatalf("resolved policy ranges must be recorded for explain: %+v", p.TimeOps)
	}
}

func TestPolicyIsPartOfTheCacheKey(t *testing.T) {
	f := shop()
	spec := Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}
	hashOf := func(sec *SecurityContext) string {
		p, err := planWith(t, f, spec, sec)
		if err != nil {
			t.Fatal(err)
		}
		h, _ := p.Hash()
		return h
	}
	open := hashOf(nil)
	restricted := hashOf(policy([]RowRule{{Field: "status", Op: OpEq, Value: "paid"}}, nil))
	otherRows := hashOf(policy([]RowRule{{Field: "status", Op: OpEq, Value: "refunded"}}, nil))
	otherVersion := hashOf(&SecurityContext{PolicyVersion: "p-8", Rows: []RowRule{{Field: "status", Op: OpEq, Value: "paid"}}})
	columns := hashOf(policy(nil, []string{"orders.total_cents_sum"}))
	if open == restricted || restricted == otherRows || restricted == otherVersion || open == columns {
		t.Fatalf("distinct security contexts must yield distinct plan hashes: %s %s %s %s %s", open, restricted, otherRows, otherVersion, columns)
	}
	if restricted != hashOf(policy([]RowRule{{Field: "status", Op: OpEq, Value: "paid"}}, nil)) {
		t.Fatal("the same policy must yield the same hash")
	}
}

func TestAClientCannotSupplyAPolicy(t *testing.T) {
	for name, raw := range map[string]string{
		"a security context":  `{"model":"orders","measures":["row_count"],"security":{"rows":[]}}`,
		"a row rule":          `{"model":"orders","measures":["row_count"],"rows":[{"field":"status","op":"eq","value":"x"}]}`,
		"policy_version":      `{"model":"orders","measures":["row_count"],"policy_version":"p-7"}`,
		"a filter source":     `{"model":"orders","measures":["row_count"],"filters":[{"field":"status","op":"eq","value":"x","source":"policy"}]}`,
		"column restrictions": `{"model":"orders","measures":["row_count"],"restrictions":{"hidden":[]}}`,
	} {
		if _, err := ParseQuerySpec([]byte(raw)); codeOf(err) != CodeInvalidSpec {
			t.Errorf("%s: must be rejected as an unknown field, got %v", name, err)
		}
	}
	// A filter that merely looks like a policy predicate is a user filter.
	spec, err := ParseQuerySpec([]byte(`{"model":"orders","measures":["row_count"],"filters":[{"field":"status","op":"eq","value":"paid"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan(t, shop(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if p.Security != nil || len(p.Filters) != 1 || p.Filters[0].Source != "user" {
		t.Fatalf("%+v %+v", p.Security, p.Filters)
	}
}

func TestABrokenPolicyFailsClosed(t *testing.T) {
	f := shop()
	for name, rule := range map[string]RowRule{
		"unknown field":   {Field: "nope", Op: OpEq, Value: "x"},
		"ambiguous field": {Field: "name", Op: OpEq, Value: "x"},
		"a measure":       {Field: "total_cents_sum", Op: OpEq, Value: 1.0},
		"a type mismatch": {Field: "status", Op: OpGt, Value: 1.0},
		"a bad operator":  {Field: "status", Op: OpRelative, Value: "today"},
		"a bad range":     {Field: "placed_at", Op: OpRelative, Value: "whenever"},
		"a string for in": {Field: "status", Op: OpIn, Value: "paid"},
		"a list for eq":   {Field: "status", Op: OpEq, Value: []any{"paid"}},
		"a range object":  {Field: "placed_at", Op: OpRelative, Value: map[string]any{"relative": "today"}},
	} {
		_, err := planWith(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10}, policy([]RowRule{rule}, nil))
		pe := wantCode(t, err, CodePolicyBroken)
		// What is wrong goes into the details; the message tells the user
		// only what they can act on.
		if detailOf(pe, "field") == "<nil>" || detailOf(pe, "reason") == "<nil>" || strings.Contains(pe.Message, "invalid relative range") {
			t.Errorf("%s: field, op and reason must be detailed apart from the message: %v", name, pe)
		}
	}
}

func TestColumnRestrictions(t *testing.T) {
	f := shop()
	f.sum("customers", "credit_sum", "id")
	f.derived("orders", "plus_credit", "credit_sum + 1")
	hidden := []string{"customers.country", "orders.total_cents_sum", "customers.credit_sum"}
	cases := []struct {
		name  string
		spec  Spec
		field string
	}{
		{"as a dimension", Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Limit: 10}, "customers.country"},
		{"by its bare name", Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "country"}}, Limit: 10}, "customers.country"},
		{"as a measure", Spec{Model: "orders", Measures: []string{"total_cents_sum"}, Limit: 10}, "orders.total_cents_sum"},
		{"as a filter", Spec{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "customers.country", Op: OpEq, Value: "IR"}}, Limit: 10}, "customers.country"},
		{"as a sort key", Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "customers.country"}}, Sort: []SortSpec{{Field: "customers.country"}}, Limit: 10}, "customers.country"},
		{"inside a derived measure", Spec{Model: "orders", Measures: []string{"plus_credit"}, Limit: 10}, "customers.credit_sum"},
	}
	for _, tc := range cases {
		_, err := planWith(t, f, tc.spec, policy(nil, hidden))
		if codeOf(err) != CodeRestrictedField {
			t.Errorf("%s: want RESTRICTED_FIELD, got %v", tc.name, err)
			continue
		}
		if fields, _ := detailOf(errPlan(err), "fields").([]string); len(fields) == 0 || fields[0] != tc.field {
			t.Errorf("%s: the restricted fields must be named, got %v", tc.name, err)
		}
	}
	// A hidden field that is not requested costs nothing: no error, no join.
	p, err := planWith(t, f, Spec{Model: "orders", Measures: []string{"distinct_customers"}, Limit: 10}, policy(nil, hidden))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Joins) != 0 || !reflect.DeepEqual(p.Restrictions.Hidden, []string{"customers.country", "customers.credit_sum", "orders.total_cents_sum"}) {
		t.Fatalf("%+v %+v", p.Joins, p.Restrictions)
	}
	// A row policy may filter on a column the principal cannot see.
	p, err = planWith(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Limit: 10},
		policy([]RowRule{{Field: "customers.country", Op: OpEq, Value: "IR"}}, hidden))
	if err != nil {
		t.Fatalf("a row policy may use a hidden column: %v", err)
	}
	q, _ := Compile(p)
	if !strings.Contains(q.SQL, `"customers"."country" = $1`) {
		t.Fatalf("sql: %s", q.SQL)
	}
	// Hiding a field also hides it as a policy target for the client's
	// filters: the only way it reaches the query is the policy itself.
	if _, err := planWith(t, f, Spec{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "country"}}, Limit: 10}, policy(nil, hidden)); codeOf(err) != CodeRestrictedField {
		t.Fatalf("got %v", err)
	}
}
