package querying

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// The golden corpus is the planner's output for a fixed set of cases, kept
// as reviewed files: a change in what a spec compiles to, or in how a
// rejection is explained, shows up as a diff in review.
//
//	go test ./internal/domain/querying -run TestGoldenCorpus -update
//
// rewrites the files; do it only together with the change that justifies it.

// shopWith is shop() plus optional relationships to regions, so the same
// fixture serves the path-selection cases.
func shopWith(customersToRegions, productsToRegions bool) *fixture {
	f := shop()
	if customersToRegions {
		f.join("customers", "regions", CardManyToOne, "region_id", "id")
	}
	if productsToRegions {
		f.join("products", "regions", CardManyToOne, "region_id", "id")
	}
	return f
}

func asOf(y int, mo time.Month, d, h int) time.Time {
	return time.Date(y, mo, d, h, 0, 0, 0, time.UTC)
}

type goldenCase struct {
	name  string
	about string
	input func() PlanInput
}

func goldenCases() []goldenCase {
	plan := func(f func() (*fixture, Spec)) func() PlanInput {
		return func() PlanInput {
			fx, spec := f()
			return PlanInput{Spec: spec, Principal: testPrincipal, Semantic: fx.layer(), AsOf: testAsOf}
		}
	}
	spec := func(model string, measures []string, dims []DimensionSpec, rest func(s *Spec)) Spec {
		s := Spec{Model: model, Measures: measures, Dimensions: dims, Limit: 100}
		if rest != nil {
			rest(&s)
		}
		return s
	}
	dim := func(names ...string) []DimensionSpec {
		out := make([]DimensionSpec, 0, len(names))
		for _, n := range names {
			out = append(out, DimensionSpec{Name: n})
		}
		return out
	}
	by := func(name string) []DimensionSpec { return []DimensionSpec{{Name: name}} }

	// A model with every field type, for the filter and aggregate cases.
	typed := func() *fixture {
		f := newFixture()
		f.model("events", map[string]semantic.FieldType{
			"status": semantic.FieldString, "amount": semantic.FieldNumber,
			"active": semantic.FieldBool, "happened_at": semantic.FieldTime, "note": semantic.FieldString,
		})
		for _, agg := range []semantic.Aggregation{semantic.AggSum, semantic.AggAvg, semantic.AggMin, semantic.AggMax, semantic.AggCount, semantic.AggCountDistinct} {
			f.measures = append(f.measures, semantic.Measure{ID: "ms-events-" + string(agg), ModelID: f.modelID("events"), Name: string(agg), Agg: agg, Column: "amount"})
		}
		return f
	}

	cases := []goldenCase{
		// ---- joins --------------------------------------------------------
		{"join-one-hop", "customers is one many_to_one hop from orders.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"total_cents_sum"}, by("customers.country"), nil)
		})},
		{"join-two-hop", "categories is reached through products; the second hop joins categories to products, not to orders.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"distinct_customers"}, by("categories.name"), nil)
		})},
		{"join-three-hop", "regions is three hops away; all three are generated in order.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"distinct_customers"}, by("regions.name"), nil)
		})},
		{"join-reverse", "a query rooted at customers traverses orders → customers backwards, which flips the cardinality to one_to_many.", plan(func() (*fixture, Spec) {
			f := shop()
			f.distinct("customers", "distinct_countries", "country")
			return f, spec("customers", []string{"distinct_countries"}, by("orders.status"), nil)
		})},
		{"join-unique-shortest-path", "regions is reachable in two hops via customers and three via products → categories. The unique shortest path is used and the longer one reported.", plan(func() (*fixture, Spec) {
			return shopWith(true, false), spec("orders", []string{"total_cents_sum"}, by("regions.name"), nil)
		})},
		{"join-explicit-path", "two equally short paths reach regions. join_paths chooses the one through customers.", plan(func() (*fixture, Spec) {
			return shopWith(true, true), spec("orders", []string{"total_cents_sum"}, by("regions.name"), func(s *Spec) {
				s.JoinPaths = []JoinPathHint{{To: "regions", Via: []string{"customers", "regions"}}}
			})
		})},
		{"join-inner", "an inner relationship is rendered as INNER JOIN.", plan(func() (*fixture, Spec) {
			f := shop()
			f.joins[0].Type = "inner"
			return f, spec("orders", []string{"total_cents_sum"}, by("country"), nil)
		})},
		{"join-schema-qualified", "a model in a non-public schema is referenced with its schema; the base table too.", plan(func() (*fixture, Spec) {
			f := shop()
			f.models[1].TableSchema = "sales"
			f.models[0].TableSchema = "analytics"
			return f, spec("orders", []string{"total_cents_sum"}, by("country"), nil)
		})},
		{"join-one-to-one", "a one_to_one relationship allows any aggregate.", plan(func() (*fixture, Spec) {
			f := newFixture()
			f.model("orders", map[string]semantic.FieldType{"invoice_id": semantic.FieldNumber})
			f.model("invoices", map[string]semantic.FieldType{"id": semantic.FieldNumber, "number": semantic.FieldString})
			f.join("orders", "invoices", CardOneToOne, "invoice_id", "id")
			return f, spec("orders", []string{"orders.row_count"}, by("invoices.number"), nil)
		})},
		{"join-parallel-relationships-pinned", "two relationships join orders to customers on different keys; the hint names one by its id.", plan(func() (*fixture, Spec) {
			f := newFixture()
			f.model("orders", map[string]semantic.FieldType{"customer_id": semantic.FieldNumber, "referrer_id": semantic.FieldNumber})
			f.model("customers", map[string]semantic.FieldType{"country": semantic.FieldString, "id": semantic.FieldNumber})
			f.join("orders", "customers", CardManyToOne, "customer_id", "id")
			f.join("orders", "customers", CardManyToOne, "referrer_id", "id")
			return f, spec("orders", []string{"orders.row_count"}, by("customers.country"), func(s *Spec) {
				s.JoinPaths = []JoinPathHint{{To: "customers", Via: []string{"customers#j-002-orders-customers"}}}
			})
		})},

		// ---- aggregations -------------------------------------------------
		{"aggregation-each", "every aggregation over one column.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum", "avg", "min", "max", "count", "count_distinct"}, by("status"), nil)
		})},
		{"aggregation-grand-total", "no dimension: one row, no GROUP BY.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum", "count"}, nil, nil)
		})},
		{"aggregation-across-relationships", "measures of the base model and of a joined model in one query.", plan(func() (*fixture, Spec) {
			f := shop()
			f.sum("customers", "credit_sum", "id")
			return f, spec("orders", []string{"total_cents_sum", "customers.credit_sum"}, by("status"), nil)
		})},
		{"aggregation-sorted-by-measure", "sorting by an aggregate orders by its output alias.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"total_cents_sum"}, by("status"), func(s *Spec) {
				s.Sort = []SortSpec{{Field: "total_cents_sum", Dir: SortDesc}}
			})
		})},
		{"aggregation-count-rows-only", "COUNT(*) needs no column.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"events.row_count"}, by("status"), nil)
		})},

		// ---- time grains --------------------------------------------------
		{"time-grain-each", "every grain of a time dimension, bucketed with date_trunc; the label carries the grain.", plan(func() (*fixture, Spec) {
			var dims []DimensionSpec
			for _, g := range []string{"hour", "day", "week", "month", "quarter", "year"} {
				dims = append(dims, DimensionSpec{Name: "happened_at", Grain: g})
			}
			return typed(), spec("events", []string{"sum"}, dims, nil)
		})},

		// ---- relative dates -----------------------------------------------
		{"relative-today", "\"today\" resolves to [midnight, next midnight) in the workspace zone; the as-of time is 2026-06-15T10:30:00Z, a Monday.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "today"}}
			})
		})},
		{"relative-yesterday", "the whole previous day.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "yesterday"}}
			})
		})},
		{"relative-last-7-days", "the seven days ending with today, half-open.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "last_7_days"}}
			})
		})},
		{"relative-last-30-days", "the thirty days ending with today, half-open.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "last_30_days"}}
			})
		})},
		{"relative-this-week", "the ISO week (Monday first) containing the as-of day.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "this_week"}}
			})
		})},
		{"relative-this-month", "the calendar month containing the as-of day.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "this_month"}}
			})
		})},
		{"relative-this-quarter", "the calendar quarter containing the as-of day.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "this_quarter"}}
			})
		})},
		{"relative-last-quarter", "the previous calendar quarter.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "last_quarter"}}
			})
		})},
		{"relative-this-year", "the calendar year containing the as-of day.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "this_year"}}
			})
		})},
		{"relative-month-to-date", "from the start of June through the whole of today — the month's future days are not included (this_month reaches July 1).", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "month_to_date"}}
			})
		})},
		{"relative-quarter-to-date", "from the start of Q2 through the whole of today.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "quarter_to_date"}}
			})
		})},
		{"relative-year-to-date", "from the start of 2026 through the whole of today.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "year_to_date"}}
			})
		})},
		{"relative-last-n-days", "the rolling form {\"relative\":\"last_n_days\",\"n\":14} canonicalizes to last_n_days:14: the 14 days ending today, half-open.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: map[string]any{"relative": "last_n_days", "n": float64(14)}}}
			})
		})},
		{"relative-last-n-months", "the rolling form {\"relative\":\"last_n_months\",\"n\":6}: six months aligned to month boundaries (January 1 through today), so a comparison shift lands on whole months.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: map[string]any{"relative": "last_n_months", "n": float64(6)}}}
			})
		})},
		{"reject-rolling-out-of-range", "a rolling length past the cap is refused with an explanation, not silently clamped.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: map[string]any{"relative": "last_n_days", "n": float64(3651)}}}
			})
		})},
		{"relative-workspace-zone", "the workspace zone decides what \"today\" is: 22:30 UTC is already the next day in Tehran, and the bounds carry the zone's offset (Iran has no daylight-saving time: +03:30 all year).", func() PlanInput {
			tehran, err := time.LoadLocation("Asia/Tehran")
			if err != nil {
				panic(err)
			}
			in := plan(func() (*fixture, Spec) {
				return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
					s.Filters = []FilterSpec{{Field: "happened_at", Op: OpRelative, Value: "today"}}
				})
			})()
			in.AsOf, in.Location = asOf(2026, 6, 15, 22).Add(30*time.Minute), tehran
			return in
		}},
		{"filter-between-date-only", "an explicit range whose upper bound is a date means \"through the end of that day\": it is widened and the range is half-open.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpBetween, Value: []any{"2026-06-01", "2026-06-15"}}}
			})
		})},
		{"filter-between-datetime", "datetime bounds carry their instant and are left alone.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpBetween, Value: []any{"2026-06-01T00:00:00Z", "2026-06-15T12:00:00Z"}}}
			})
		})},
		{"filter-before-after", "strict bounds on a time dimension.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "happened_at", Op: OpAfter, Value: "2026-06-01"}, {Field: "happened_at", Op: OpBefore, Value: "2026-06-15"}}
			})
		})},

		// ---- metrics and derived measures ---------------------------------
		{"metric-derived-simple", "a derived measure is expanded: each leaf is an aggregate of its own model; division guards its denominator.", plan(func() (*fixture, Spec) {
			f := shop()
			f.derived("orders", "aov", "total_cents_sum / row_count")
			return f, spec("orders", []string{"aov"}, by("status"), nil)
		})},
		{"metric-derived-nested", "a derived measure of a derived measure is fully inlined.", plan(func() (*fixture, Spec) {
			f := shop()
			f.derived("orders", "aov", "total_cents_sum / row_count")
			f.derived("orders", "aov_doubled", "aov * 2 + 1")
			return f, spec("orders", []string{"aov_doubled"}, nil, nil)
		})},
		{"metric-registry", "a registry metric composes semantic measures; it is labelled on its model.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"take_rate"}, by("status"), nil) })()
			in.Metrics = map[string]MetricDefinition{"take_rate": {Name: "take_rate", Formula: "total_cents_sum / 100", Model: "orders"}}
			return in
		}},
		{"metric-registry-over-metric", "a metric may reference another metric.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"share"}, nil, nil) })()
			in.Metrics = map[string]MetricDefinition{
				"take_rate": {Name: "take_rate", Formula: "total_cents_sum / 100", Model: "orders"},
				"share":     {Name: "share", Formula: "take_rate * distinct_customers", Model: "orders"},
			}
			return in
		}},
		{"metric-names-resolve-on-their-own-model", "a bare name in a formula is the measure of the formula's own model, even when the base model has one of the same name.", plan(func() (*fixture, Spec) {
			f := shop()
			f.derived("customers", "orders_per_customer", "row_count * 2")
			return f, spec("orders", []string{"customers.orders_per_customer"}, by("status"), nil)
		})},

		// ---- filters ------------------------------------------------------
		{"filter-each-operator", "every operator, each on a field of a fitting type.", plan(func() (*fixture, Spec) {
			return typed(), spec("events", []string{"sum"}, by("status"), func(s *Spec) {
				s.Filters = []FilterSpec{
					{Field: "status", Op: OpEq, Value: "paid"},
					{Field: "status", Op: OpNeq, Value: "void"},
					{Field: "status", Op: OpIn, Value: []any{"paid", "pending"}},
					{Field: "status", Op: OpNotIn, Value: []any{"void"}},
					{Field: "note", Op: OpContains, Value: "rush"},
					{Field: "note", Op: OpStartsWith, Value: "INV"},
					{Field: "note", Op: OpIsNull, Value: nil},
					{Field: "note", Op: OpNotNull, Value: nil},
					{Field: "amount", Op: OpGt, Value: 100.5},
					{Field: "amount", Op: OpGte, Value: 0.0},
					{Field: "amount", Op: OpLt, Value: 10000.0},
					{Field: "amount", Op: OpLte, Value: 9999.99},
					{Field: "active", Op: OpIsTrue, Value: nil},
					{Field: "active", Op: OpIsFalse, Value: nil},
				}
			})
		})},

		// ---- policies -----------------------------------------------------
		{"policy-row-predicates", "row policies are AND-ed into WHERE before aggregation and add the join their field needs.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"total_cents_sum"}, nil, nil) })()
			in.Security = &SecurityContext{PolicyVersion: "p-7", Rows: []RowRule{
				{Field: "status", Op: OpIn, Value: []any{"paid", "shipped"}},
				{Field: "customers.country", Op: OpEq, Value: "IR"},
			}}
			return in
		}},
		{"policy-column-restrictions", "hidden fields are recorded with the policy version; they are part of the plan, and so of the cache key.", func() PlanInput {
			in := plan(func() (*fixture, Spec) {
				return shop(), spec("orders", []string{"distinct_customers"}, by("status"), nil)
			})()
			in.Security = &SecurityContext{PolicyVersion: "p-7", Hidden: []string{"orders.total_cents_sum", "customers.country"}}
			return in
		}},
		{"policy-relative-range", "a relative range in a policy resolves with the same as-of time as the query's own.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"total_cents_sum"}, by("status"), nil) })()
			in.Security = &SecurityContext{PolicyVersion: "p-8", Rows: []RowRule{{Field: "placed_at", Op: OpRelative, Value: "last_30_days"}}}
			return in
		}},

		// ---- fan-out ------------------------------------------------------
		{"fan-out-distinct-allowed", "COUNT(DISTINCT …) is exact across a one_to_many hop; the hop is kept and reported.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"distinct_customers"}, by("products.name"), nil)
		})},
		{"fan-out-rejected", "a sum across a one_to_many hop would count rows twice; it is refused and the hop and the measure are named.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"total_cents_sum"}, by("products.name"), nil)
		})},

		// ---- rejections ---------------------------------------------------
		{"reject-ambiguous-join", "two equally short paths: the planner never picks one; the candidates are listed.", plan(func() (*fixture, Spec) {
			return shopWith(true, true), spec("orders", []string{"total_cents_sum"}, by("regions.name"), nil)
		})},
		{"reject-invalid-join-path", "an explicit path that does not exist is refused with the reason.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"total_cents_sum"}, by("regions.name"), func(s *Spec) {
				s.JoinPaths = []JoinPathHint{{To: "regions", Via: []string{"customers", "regions"}}}
			})
		})},
		{"reject-no-join-path", "a model nothing connects to.", plan(func() (*fixture, Spec) {
			f := shop()
			f.model("island", map[string]semantic.FieldType{"name": semantic.FieldString})
			return f, spec("orders", []string{"row_count"}, by("island.name"), nil)
		})},
		{"reject-invalid-join-definition", "a relationship with an unknown cardinality is ignored until a query needs it.", plan(func() (*fixture, Spec) {
			f := newFixture()
			f.model("orders", map[string]semantic.FieldType{"x_id": semantic.FieldNumber})
			f.model("x", map[string]semantic.FieldType{"name": semantic.FieldString, "id": semantic.FieldNumber})
			f.joins = []semantic.Join{{ID: "j-bad", ModelID: f.modelID("orders"), ToModelID: f.modelID("x"), Type: "left", Cardinality: "sometimes", FromColumn: "x_id", ToColumn: "id"}}
			return f, spec("orders", []string{"row_count"}, by("x.name"), nil)
		})},
		{"reject-unknown-model", "the base model does not exist in this semantic version.", plan(func() (*fixture, Spec) {
			return shop(), spec("nope", []string{"row_count"}, nil, nil)
		})},
		{"reject-unknown-field", "a measure that is neither a measure nor a published metric.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"profit"}, nil, nil)
		})},
		{"reject-ambiguous-bare-name", "a bare name that matches several fields must be qualified.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", nil, by("name"), nil)
		})},
		{"reject-invalid-grain", "a grain on a non-time dimension.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, []DimensionSpec{{Name: "status", Grain: "day"}}, nil)
		})},
		{"reject-incompatible-aggregation", "a filter on a measure: filtering aggregated results is not supported.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "total_cents_sum", Op: OpGt, Value: 10.0}}
			})
		})},
		{"reject-filter-type-mismatch", "a numeric comparison on a text field.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "status", Op: OpGt, Value: 5.0}}
			})
		})},
		{"reject-invalid-expression", "a derived measure whose formula does not parse.", plan(func() (*fixture, Spec) {
			f := shop()
			f.measures = append(f.measures, semantic.Measure{ID: "ms-bad", ModelID: f.modelID("orders"), Name: "broken", Derived: "total_cents_sum +"})
			return f, spec("orders", []string{"broken"}, nil, nil)
		})},
		{"reject-metric-cycle", "two derived measures that reference each other.", plan(func() (*fixture, Spec) {
			f := shop()
			f.derived("orders", "a", "b + 1")
			f.derived("orders", "b", "a + 1")
			return f, spec("orders", []string{"a"}, nil, nil)
		})},
		{"reject-restricted-field", "a field hidden by policy cannot be selected, however it is named.", func() PlanInput {
			in := plan(func() (*fixture, Spec) {
				return shop(), spec("orders", []string{"total_cents_sum"}, by("country"), nil)
			})()
			in.Security = &SecurityContext{PolicyVersion: "p-7", Hidden: []string{"customers.country"}}
			return in
		}},
		{"reject-budget-points", "over the weighted budget; the dimension, the current value and the limit are named.", func() PlanInput {
			// 1 join (3) + 2 group-bys (4) + 2 measures (2, and 2 more for the distinct leaf) = 11 points.
			in := plan(func() (*fixture, Spec) {
				return shop(), spec("orders", []string{"total_cents_sum", "distinct_customers"}, dim("status", "country"), nil)
			})()
			in.Budget = Budget{MaxJoins: 5, MaxFilters: 20, MaxGroupBys: 10, MaxMeasures: 20, MaxSorts: 5, MaxRowLimit: 10000, MaxPoints: 10}
			return in
		}},
		{"reject-budget-row-limit", "a row limit above the configured maximum.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) { s.Limit = 100000 })
		})},
		{"reject-unidentified-principal", "a request without an identified principal never reaches the data.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"row_count"}, nil, nil) })()
			in.Principal = Principal{Role: "admin"}
			return in
		}},
		{"reject-malformed-spec", "an unknown operator and an unselected sort key.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) {
				s.Sort = []SortSpec{{Field: "status"}}
			})
		})},
		{"reject-broken-policy", "a row policy that cannot be applied fails closed: the query is refused, never widened.", func() PlanInput {
			in := plan(func() (*fixture, Spec) { return shop(), spec("orders", []string{"row_count"}, nil, nil) })()
			in.Security = &SecurityContext{PolicyVersion: "p-9", Rows: []RowRule{{Field: "placed_at", Op: OpRelative, Value: "whenever"}}}
			return in
		}},

		// ---- injection ----------------------------------------------------
		{"injection-field-name", "a field name that tries to end its identifier is rejected before any lookup.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, []DimensionSpec{{Name: `status"; DROP TABLE orders; --`}}, nil)
		})},
		{"injection-model-name", "a hostile model name.", plan(func() (*fixture, Spec) {
			return shop(), spec(`orders"; DROP TABLE orders; --`, []string{"row_count"}, nil, nil)
		})},
		{"injection-filter-operator", "a hostile operator.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "status", Op: FilterOp("= 1 OR 1=1 --"), Value: "x"}}
			})
		})},
		{"injection-join-path", "a hostile entry in an explicit join path.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"distinct_customers"}, by("regions.name"), func(s *Spec) {
				s.JoinPaths = []JoinPathHint{{To: "regions", Via: []string{`products") OR 1=1 --`}}}
			})
		})},
		{"injection-formula", "a derived-measure formula that tries to carry SQL.", plan(func() (*fixture, Spec) {
			f := shop()
			f.measures = append(f.measures, semantic.Measure{ID: "ms-bad", ModelID: f.modelID("orders"), Name: "evil", Derived: "row_count; DROP TABLE orders; --"})
			return f, spec("orders", []string{"evil"}, nil, nil)
		})},
		{"injection-value-is-bound", "a hostile value never reaches the SQL text: it is one bound parameter.", plan(func() (*fixture, Spec) {
			return shop(), spec("orders", []string{"row_count"}, nil, func(s *Spec) {
				s.Filters = []FilterSpec{{Field: "status", Op: OpIn, Value: []any{"x'); DROP TABLE orders; --", `y" OR "1"="1`}}}
			})
		})},
	}
	return cases
}

// renderGolden is the reviewed content of one case.
func renderGolden(t *testing.T, c goldenCase) string {
	t.Helper()
	p, err := Plan(c.input())
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n# %s\n", c.name, c.about)
	if err != nil {
		code, ok := AsPlanCode(err)
		if !ok {
			t.Fatalf("%s: untyped error %T: %v", c.name, err, err)
		}
		var pe *PlanError
		if !errors.As(err, &pe) {
			t.Fatalf("%s: %T is not a *PlanError", c.name, err)
		}
		fmt.Fprintf(&sb, "ERROR %s\n%s\n", code, pe.Message)
		if len(pe.Details) > 0 {
			raw, _ := json.Marshal(pe.Details)
			fmt.Fprintf(&sb, "DETAILS %s\n", raw)
		}
		return sb.String()
	}
	q, err := Compile(p)
	if err != nil {
		t.Fatalf("%s: a plan the planner accepted must compile: %v", c.name, err)
	}
	assertSQLWhitelisted(t, q.SQL)
	assertBoundValues(t, q, p)
	params, _ := json.Marshal(q.Params)
	plan, _ := json.MarshalIndent(p, "", "  ")
	fmt.Fprintf(&sb, "SQL %s\nPARAMS %s\nPLAN %s\n", q.SQL, params, plan)
	return sb.String()
}

// updateGolden rewrites the golden files to the current output.
var updateGolden = flag.Bool("update", false, "rewrite the golden files of the query planner to its current output")

func TestGoldenCorpus(t *testing.T) {
	update := updateGolden
	dir := filepath.Join("testdata", "golden")
	for _, c := range goldenCases() {
		t.Run(c.name, func(t *testing.T) {
			got := renderGolden(t, c)
			path := filepath.Join(dir, c.name+".golden")
			if *update {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("no golden file (run with -update to create it): %v", err)
			}
			if string(want) != got {
				t.Fatalf("golden mismatch for %s — the planner's output changed; if that is intended, review it and run with -update\n--- golden\n%s\n--- got\n%s", c.name, want, got)
			}
		})
	}
}

// TestGoldenCorpusIsComplete makes sure a renamed case cannot leave an
// orphaned golden file behind.
func TestGoldenCorpusIsComplete(t *testing.T) {
	names := map[string]bool{}
	for _, c := range goldenCases() {
		names[c.name+".golden"] = true
	}
	entries, err := os.ReadDir(filepath.Join("testdata", "golden"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !names[e.Name()] {
			t.Errorf("golden file %s has no case", e.Name())
		}
	}
}
