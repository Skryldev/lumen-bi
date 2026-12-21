package querying

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// The invariants every input must preserve, checked by both fuzz targets:
//
//   - the pipeline never panics;
//   - every rejection is a typed planning error, so the HTTP layer can map it;
//   - when a plan compiles, the SQL consists only of tokens the compiler
//     emits and every value travels as a bound parameter;
//   - the same input yields the same plan and the same SQL;
//   - a plan survives its canonical serialization unchanged.

func checkPipeline(t *testing.T, spec Spec, layer SemanticLayer, sec *SecurityContext) {
	t.Helper()
	in := PlanInput{Spec: spec, Principal: testPrincipal, Semantic: layer, AsOf: testAsOf, Security: sec}
	p, err := Plan(in)
	if err != nil {
		if !IsPlanError(err) {
			t.Fatalf("untyped error %T: %v", err, err)
		}
		return
	}
	q, err := Compile(p)
	if err != nil {
		if !IsPlanError(err) {
			t.Fatalf("untyped compile error %T: %v", err, err)
		}
		return
	}
	assertSQLWhitelisted(t, q.SQL)
	assertBoundValues(t, q, p)

	again, err := Plan(in)
	if err != nil {
		t.Fatalf("planning is not deterministic: %v", err)
	}
	other, err := Compile(again)
	if err != nil || other.SQL != q.SQL {
		t.Fatalf("planning is not deterministic:\n%s\n%s\n%v", q.SQL, other.SQL, err)
	}
	h1, _ := p.Hash()
	h2, _ := again.Hash()
	if h1 != h2 {
		t.Fatal("the plan hash is not stable")
	}

	raw, err := p.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var back LogicalQueryPlan
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("a plan must deserialize: %v\n%s", err, raw)
	}
	raw2, err := back.CanonicalJSON()
	if err != nil || !bytes.Equal(raw, raw2) {
		t.Fatalf("a plan must survive its serialization:\n%s\n%s\n%v", raw, raw2, err)
	}
	if q2, err := Compile(&back); err != nil || q2.SQL != q.SQL {
		t.Fatalf("a deserialized plan must compile to the same SQL: %v\n%s\n%s", err, q2.SQL, q.SQL)
	}
}

// FuzzQuerySpec feeds arbitrary bytes to the parser and the planner.
func FuzzQuerySpec(f *testing.F) {
	for _, seed := range []string{
		`{"model":"orders","measures":["total_cents_sum"],"dimensions":[{"name":"status"}],"limit":10}`,
		`{"model":"orders","measures":["total_cents_sum"],"dimensions":[{"name":"regions.name"}],"limit":10}`,
		`{"model":"orders","measures":["distinct_customers"],"dimensions":[{"name":"regions.name"}],"limit":10,"join_paths":[{"to":"regions","via":["products","categories","regions"]}]}`,
		`{"model":"orders","measures":["row_count"],"filters":[{"field":"placed_at","op":"relative","value":{"relative":"last_7_days"}}],"limit":10}`,
		`{"model":"orders","measures":["row_count"],"filters":[{"field":"placed_at","op":"between","value":["2026-01-01","2026-01-31"]}],"limit":10}`,
		`{"model":"orders","measures":["row_count"],"filters":[{"field":"status","op":"in","value":["a","b"]}],"sort":[{"field":"status","dir":"desc"}],"limit":10}`,
		`{"model":"orders","measures":["row_count"],"filters":[{"field":"status"; DROP TABLE orders; --","op":"eq","value":"x"}]}`,
		`{"model":"orders\",\"measures\":[\"row_count\"],\"limit\":1e999}`,
		`{"model":"orders","measures":["row_count"],"limit":-1}`,
		`{"model":"orders","measures":["row_count"],"sql":"SELECT 1"}`,
		`{"model":"orders","measures":[],"dimensions":[],"limit":10}`,
		`{"model":"orders","dimensions":[{"name":"placed_at","grain":"month"}],"limit":10}`,
		`{"model":"customers","measures":["row_count"],"dimensions":[{"name":"orders.status"}],"limit":10}`,
		`{"model":"orders","measures":["row_count"],"join_paths":[{"to":"regions","via":["products#j-002-orders-products"]}],"dimensions":[{"name":"regions.name"}],"limit":10}`,
	} {
		f.Add([]byte(seed))
	}
	layer := shop().layer()
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			t.Skip("oversized")
		}
		spec, err := ParseQuerySpec(raw)
		if err != nil {
			if !IsPlanError(err) {
				t.Fatalf("untyped parse error %T: %v", err, err)
			}
			return
		}
		checkPipeline(t, spec, layer, nil)
		// The same spec under a row policy and a column restriction.
		checkPipeline(t, spec, layer, policy([]RowRule{{Field: "status", Op: OpIn, Value: []any{"paid"}}}, []string{"customers.country", "orders.total_cents_sum"}))
	})
}

// FuzzSemanticIdentifiers feeds arbitrary text into every identifier the
// semantic layer contributes to SQL: table, schema, column and join keys.
func FuzzSemanticIdentifiers(f *testing.F) {
	f.Add("orders", "public", "orders", "customer_id", "id", "status")
	f.Add("x\"; DROP TABLE orders; --", "a\"b", "t; select 1", "c --", "id", "name")
	f.Add("t", "s", "t", "ид", "Col With Space", "name")
	f.Add("t", "s", "1", "_", "a.b", "name")
	f.Add("", "", "", "", "", "")
	f.Add("t", "PUBLIC", "Orders", "ID", "id", "NAME")
	f.Fuzz(func(t *testing.T, table, schema, baseColumn, joinColumn, toColumn, dimColumn string) {
		layer := SemanticLayer{Version: 1,
			Models: []semantic.Model{
				{ID: "m-orders", Name: "orders", TableSchema: schema, TableName: table},
				{ID: "m-x", Name: "x", TableName: "x"},
			},
			Dimensions: []semantic.Dimension{
				{ID: "d1", ModelID: "m-orders", Name: "status", Type: semantic.FieldString, Column: dimColumn},
				{ID: "d2", ModelID: "m-x", Name: "label", Type: semantic.FieldString, Column: "label"},
			},
			Measures: []semantic.Measure{{ID: "ms1", ModelID: "m-orders", Name: "row_count", Agg: semantic.AggCount}},
			Joins:    []semantic.Join{{ID: "j1", ModelID: "m-orders", ToModelID: "m-x", Type: "left", Cardinality: CardManyToOne, FromColumn: joinColumn, ToColumn: toColumn}},
		}
		for _, spec := range []Spec{
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "status"}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Dimensions: []DimensionSpec{{Name: "x.label"}}, Limit: 10},
			{Model: "orders", Measures: []string{"row_count"}, Filters: []FilterSpec{{Field: "status", Op: OpEq, Value: "a"}}, Limit: 10},
		} {
			checkPipeline(t, spec, layer, nil)
		}
	})
}

// FuzzRelativeRange checks that every named range resolves to two bounds
// with from < to for any instant.
func FuzzRelativeRange(f *testing.F) {
	f.Add(int64(0), uint8(0))
	f.Add(int64(1781812200), uint8(4))
	f.Add(int64(1767225600), uint8(8))
	f.Fuzz(func(t *testing.T, unix int64, which uint8) {
		ranges := []RelativeDate{RelToday, RelYesterday, RelLast7Days, RelLast30Days, RelThisWeek, RelThisMonth, RelThisQuarter, RelLastQuarter, RelThisYear}
		from, to := resolveRelative(ranges[int(which)%len(ranges)], time.Unix(unix, 0).UTC())
		a, err := time.Parse(time.RFC3339, from)
		if err != nil {
			t.Fatalf("from %q: %v", from, err)
		}
		b, err := time.Parse(time.RFC3339, to)
		if err != nil {
			t.Fatalf("to %q: %v", to, err)
		}
		if !a.Before(b) {
			t.Fatalf("range must be non-empty: %s .. %s", from, to)
		}
		// Both bounds are local midnights in the zone they were resolved in.
		if h, m, s := a.Clock(); h != 0 || m != 0 || s != 0 {
			t.Fatalf("bound is not a midnight: %s", from)
		}
	})
}
