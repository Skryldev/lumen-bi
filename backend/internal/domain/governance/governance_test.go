package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

const (
	alice = "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5b"
	bob   = "8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5c"
)

var (
	viewer = Principal{ID: alice, Role: authz.RoleViewer}
	editor = Principal{ID: bob, Role: authz.RoleEditor}
	boss   = Principal{ID: alice, Role: authz.RoleAdmin}
	asOf   = time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	utc    = time.UTC
)

// shop is a small published layer: orders (status, total, placed_at) and
// customers (country).
func shop() querying.SemanticLayer {
	return querying.SemanticLayer{
		Version: 3,
		Models: []semantic.Model{
			{ID: "m-orders", Name: "orders", TableName: "orders"},
			{ID: "m-customers", Name: "customers", TableName: "customers"},
		},
		Dimensions: []semantic.Dimension{
			{ID: "d-1", ModelID: "m-orders", Name: "status", Type: semantic.FieldString, Column: "status"},
			{ID: "d-2", ModelID: "m-orders", Name: "total", Type: semantic.FieldNumber, Column: "total"},
			{ID: "d-3", ModelID: "m-orders", Name: "placed_at", Type: semantic.FieldTime, Column: "placed_at"},
			{ID: "d-4", ModelID: "m-customers", Name: "country", Type: semantic.FieldString, Column: "country"},
		},
		Measures: []semantic.Measure{
			{ID: "ms-1", ModelID: "m-orders", Name: "row_count", Agg: semantic.AggCount},
			{ID: "ms-2", ModelID: "m-orders", Name: "total_sum", Agg: semantic.AggSum, Column: "total"},
		},
	}
}

func row(id, field, op string, value any) Policy {
	return Policy{ID: id, DataSourceID: "ds", Name: id, Kind: KindRow, Field: field, Op: op, Value: value, Enabled: true}
}

func column(id string, hidden ...string) Policy {
	return Policy{ID: id, DataSourceID: "ds", Name: id, Kind: KindColumn, Hidden: hidden, Enabled: true}
}

func wantProblem(t *testing.T, err error, key string, contains ...string) {
	t.Helper()
	var pe *querying.PlanError
	if !errors.As(err, &pe) || pe.Code != querying.CodeInvalidSpec {
		t.Fatalf("want INVALID_SPEC, got %v", err)
	}
	found := false
	for _, d := range pe.Details {
		if d.Key == key {
			found = true
		}
	}
	if !found {
		t.Fatalf("want a %q detail in %v", key, pe)
	}
	for _, s := range contains {
		if !strings.Contains(pe.Message, s) {
			t.Fatalf("message %q must mention %q", pe.Message, s)
		}
	}
}

func TestAppliesTo(t *testing.T) {
	byRole := row("r", "orders.status", "eq", "paid")
	byRole.Role = "viewer"
	byUser := row("r", "orders.status", "eq", "paid")
	byUser.UserID = bob
	both := row("r", "orders.status", "eq", "paid")
	both.Role, both.UserID = "editor", bob
	disabled := column("c", "orders.total")
	disabled.Enabled = false
	cases := []struct {
		name      string
		policy    Policy
		principal Principal
		want      bool
	}{
		{"everyone, to a viewer", row("r", "orders.status", "eq", "paid"), viewer, true},
		{"everyone, to an editor", row("r", "orders.status", "eq", "paid"), editor, true},
		{"by role, matching", byRole, viewer, true},
		{"by role, another role", byRole, editor, false},
		{"by user, that user", byUser, editor, true},
		{"by user, someone else", byUser, viewer, false},
		{"by role and user, both match", both, editor, true},
		{"by role and user, the user has another role", func() Policy { p := both; p.Role = "viewer"; return p }(), editor, false},
		{"disabled, never", disabled, viewer, false},
		{"an administrator is never restricted", column("c", "orders.total"), boss, false},
		{"an administrator is never restricted, even by name", byUser, Principal{ID: bob, Role: authz.RoleAdmin}, false},
	}
	for _, tc := range cases {
		if got := tc.policy.AppliesTo(tc.principal); got != tc.want {
			t.Errorf("%s: AppliesTo = %v", tc.name, got)
		}
	}
}

func TestResolveANDsRowsAndUnionsHidden(t *testing.T) {
	paid := row("b", "orders.status", "eq", "paid")
	year := row("a", "orders.placed_at", "gte", "2026-01-01")
	paid.UserID = alice
	year.Role = "viewer"
	countries := column("c", "customers.country")
	totals := column("d", "orders.total", "customers.country")

	ctx := Resolve([]Policy{paid, year, countries, totals}, viewer)
	if ctx == nil || len(ctx.Rows) != 2 || len(ctx.Hidden) != 2 {
		t.Fatalf("viewer: %+v", ctx)
	}
	// By policy id, whatever order they were stored or apply in.
	if ctx.Rows[0].Field != "orders.placed_at" || ctx.Rows[1].Field != "orders.status" {
		t.Fatalf("rows must be ordered by policy id: %+v", ctx.Rows)
	}
	if ctx.Hidden[0] != "customers.country" || ctx.Hidden[1] != "orders.total" {
		t.Fatalf("hidden must be sorted and deduplicated: %v", ctx.Hidden)
	}
	if ctx.PolicyVersion == "" {
		t.Fatal("the context must carry a policy version")
	}

	// bob is an editor: the role policy and the user policy do not reach
	// him, the two column policies do.
	ctx = Resolve([]Policy{paid, year, countries, totals}, editor)
	if ctx == nil || len(ctx.Rows) != 0 || len(ctx.Hidden) != 2 {
		t.Fatalf("editor: %+v", ctx)
	}

	// An administrator gets no context at all.
	if ctx := Resolve([]Policy{paid, year, countries, totals}, boss); ctx != nil {
		t.Fatalf("an administrator must not be restricted: %+v", ctx)
	}

	// A disabled policy is not applied.
	disabled := totals
	disabled.Enabled = false
	if ctx := Resolve([]Policy{disabled}, viewer); ctx != nil {
		t.Fatalf("a disabled policy must leave the principal unrestricted: %+v", ctx)
	}
}

func TestPolicyVersionFollowsTheRulesNotTheirNames(t *testing.T) {
	paid := row("a", "orders.status", "eq", "paid")
	other := row("z", "orders.status", "eq", "paid")
	other.Name = "renamed"

	a := Resolve([]Policy{paid}, viewer)
	b := Resolve([]Policy{other}, viewer)
	if a.PolicyVersion != b.PolicyVersion {
		t.Fatalf("the same rule must share a version whatever its id or name: %s vs %s", a.PolicyVersion, b.PolicyVersion)
	}

	// Input order never matters.
	swapped := Resolve([]Policy{paid, column("b", "orders.total")}, viewer)
	straight := Resolve([]Policy{column("b", "orders.total"), paid}, viewer)
	if swapped.PolicyVersion != straight.PolicyVersion {
		t.Fatal("the policy set order must not change the version")
	}

	// Any change to a rule is another version: a value, a hidden field, an
	// extra rule, a rule removed.
	changed := []Policy{
		row("a", "orders.status", "eq", "refunded"),
		column("a", "orders.total"),
		row("a", "orders.status", "neq", "paid"),
	}
	base := Resolve([]Policy{paid}, viewer).PolicyVersion
	for i, p := range changed {
		if v := Resolve([]Policy{p}, viewer).PolicyVersion; v == base {
			t.Errorf("change %d must produce another version", i)
		}
	}
	withMore := Resolve([]Policy{paid, column("b", "orders.total")}, viewer).PolicyVersion
	if withMore == base || withMore == Resolve([]Policy{paid, row("b", "orders.total", "gt", 10.0)}, viewer).PolicyVersion {
		t.Fatal("adding or changing a second rule must produce another version")
	}
}

func TestResolveNormalizesNumbers(t *testing.T) {
	// From JSON, from an integer, from a nested list: the planner only
	// recognises float64, so the context must carry float64.
	var fromJSON any
	_ = json.Unmarshal([]byte(`[1, 2.5]`), &fromJSON)
	cases := []any{10, int64(10), json.Number("10"), fromJSON.([]any)[0], []any{1, json.Number("2")}}
	for i, v := range cases {
		ctx := Resolve([]Policy{row("a", "orders.total", "gt", v)}, viewer)
		switch value := ctx.Rows[0].Value.(type) {
		case float64:
		case []any:
			for _, item := range value {
				if _, ok := item.(float64); !ok {
					t.Errorf("case %d: %v is not float64", i, item)
				}
			}
		default:
			t.Errorf("case %d: %T is not float64", i, ctx.Rows[0].Value)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := []Policy{
		row("a", "orders.status", "eq", "paid"),
		row("a", "orders.status", "in", []any{"paid", "shipped"}),
		row("a", "orders.total", "gt", 10.0),
		row("a", "orders.placed_at", "between", []any{"2026-01-01", "2026-06-30"}),
		column("a", "orders.total", "customers.country"),
	}
	for i, p := range ok {
		if err := p.Normalize().Validate(); err != nil {
			t.Errorf("case %d: %v", i, err)
		}
	}

	bad := []struct {
		name   string
		policy Policy
		key    string // the detail that names the offending fact
	}{
		{"no name", Policy{Kind: KindRow, Field: "orders.status", Op: "eq", Value: "x"}, "name"},
		{"too long a name", row(strings.Repeat("n", maxNameRunes+1), "orders.status", "eq", "x"), "name"},
		{"no kind", Policy{Name: "n", Field: "orders.status", Op: "eq", Value: "x"}, "kind"},
		{"a bare field", row("a", "status", "eq", "x"), "field"},
		{"a model only", row("a", "orders.", "eq", "x"), "field"},
		{"an injected field", row("a", "orders.status; drop", "eq", "x"), "field"},
		{"three parts", row("a", "a.b.c", "eq", "x"), "field"},
		{"relative is not a policy operator", row("a", "orders.placed_at", "relative", "today"), "op"},
		{"no operator", row("a", "orders.status", "", "x"), "op"},
		{"eq with a list", row("a", "orders.status", "eq", []any{"x"}), "value"},
		{"in with a scalar", row("a", "orders.status", "in", "x"), "value"},
		{"in with an empty list", row("a", "orders.status", "in", []any{}), "value"},
		{"between with one bound", row("a", "orders.placed_at", "between", []any{"2026-01-01"}), "value"},
		{"a missing value", row("a", "orders.status", "eq", nil), "value"},
		{"a role of administrator", func() Policy { p := row("a", "orders.status", "eq", "x"); p.Role = "admin"; return p }(), "role"},
		{"an unknown role", func() Policy { p := row("a", "orders.status", "eq", "x"); p.Role = "owner"; return p }(), "role"},
		{"a malformed user id", func() Policy { p := row("a", "orders.status", "eq", "x"); p.UserID = "bob"; return p }(), "user_id"},
		{"a column policy with nothing", Policy{Name: "n", Kind: KindColumn, Enabled: true}, "hidden"},
		{"a column policy with a bare field", column("a", "total"), "hidden"},
		{"too many hidden fields", column("a", hiddenFields(maxHiddenFields+1)...), "hidden"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.policy.Normalize().Validate()
			if err == nil {
				t.Fatal("expected a refusal")
			}
			wantProblem(t, err, tc.key)
		})
	}
}

func hiddenFields(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("orders.f%d", i)
	}
	return out
}

func TestNormalize(t *testing.T) {
	p := column("a", " customers.country ", "orders.total", "orders.total", "")
	p = p.Normalize()
	if got := strings.Join(p.Hidden, ","); got != "customers.country,orders.total" {
		t.Fatalf("hidden must be trimmed, deduplicated and sorted: %q", got)
	}
	p = Policy{Name: "  paid only  ", Kind: KindRow, Hidden: []string{" "}}.Normalize()
	if p.Name != "paid only" || p.Hidden != nil {
		t.Fatalf("%+v", p)
	}
}

func TestCheckAgainstThePublishedLayer(t *testing.T) {
	layer := shop()
	good := []Policy{
		row("a", "orders.status", "eq", "paid"),
		row("a", "orders.total", "gte", 0),
		row("a", "orders.placed_at", "between", []any{"2026-01-01", "2026-06-30"}),
		column("a", "orders.total", "orders.total_sum", "customers.country"),
	}
	for i, p := range good {
		if err := Check(p, layer, asOf, utc); err != nil {
			t.Errorf("case %d: %v", i, err)
		}
	}

	bad := []struct {
		name     string
		policy   Policy
		key      string
		contains string
	}{
		{"an unknown dimension", row("a", "orders.region", "eq", "west"), "field", "not a dimension"},
		{"a measure used as a filter", row("a", "orders.total_sum", "gt", 5), "field", "not a dimension"},
		{"a number for a text field", row("a", "orders.status", "eq", 1), "field", "cannot be applied"},
		{"text for a number field", row("a", "orders.total", "gt", "many"), "field", "cannot be applied"},
		{"between on a text field", row("a", "orders.status", "between", []any{"a", "b"}), "field", "cannot be applied"},
		{"an unknown hidden field", column("a", "orders.total", "orders.secret"), "hidden", "not a field"},
		{"a model that is not there", column("a", "invoices.total"), "hidden", "not a field"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := Check(tc.policy, layer, asOf, utc)
			if err == nil {
				t.Fatal("expected a refusal")
			}
			wantProblem(t, err, tc.key, tc.contains)
		})
	}

	// What Check accepts, the planner applies: the resolved context plans.
	for _, p := range good {
		p = p.Normalize()
		if err := p.Validate(); err != nil {
			t.Fatalf("validate %s: %v", p.ID, err)
		}
	}
}

func TestInspectReportsBrokenPolicies(t *testing.T) {
	layer := shop()
	fine := row("a", "orders.status", "eq", "paid")
	gone := column("b", "orders.region")
	off := row("c", "orders.nope", "eq", "x")
	off.Enabled = false

	views := Inspect([]Policy{fine, gone, off}, &layer, asOf, utc)
	if views[0].Status != StatusOk || views[0].Problem != nil {
		t.Fatalf("an applicable policy is ok: %+v", views[0])
	}
	if views[1].Status != StatusBroken || views[1].Problem == nil || views[1].Problem.Code != string(querying.CodeInvalidSpec) {
		t.Fatalf("a policy over a missing field is broken: %+v", views[1])
	}
	// A disabled policy is checked too, so the problem is known before it
	// is switched back on — but it is not one a publish has to report.
	if views[2].Status != StatusBroken {
		t.Fatalf("a disabled policy is still checked: %+v", views[2])
	}
	if broken := Broken(views); len(broken) != 1 || broken[0].ID != "b" {
		t.Fatalf("only enabled broken policies concern a publish: %+v", broken)
	}

	// Nothing published: nothing can be checked.
	views = Inspect([]Policy{fine}, nil, asOf, utc)
	if views[0].Status != StatusUnchecked {
		t.Fatalf("without a published layer the policy is unchecked: %+v", views[0])
	}
}

func TestPolicyErrorsArePlannerErrors(t *testing.T) {
	// A refusal is a *querying.PlanError with INVALID_SPEC, so the HTTP
	// layer renders it as a typed 400 without any special case.
	err := Policy{}.Normalize().Validate()
	var pe *querying.PlanError
	if !errors.As(err, &pe) || pe.Code != querying.CodeInvalidSpec {
		t.Fatalf("%T %v", err, err)
	}
	if !querying.IsPlanError(err) {
		t.Fatal("IsPlanError must recognise a policy refusal")
	}
}

func TestFieldsIndex(t *testing.T) {
	f := IndexFields(shop())
	for _, key := range []string{"orders.status", "orders.total", "orders.placed_at", "customers.country"} {
		if !f.HasDimension(key) || key != "orders.total" && !f.Has(key) {
			t.Errorf("%s must be a dimension", key)
		}
	}
	for _, key := range []string{"orders.row_count", "orders.total_sum"} {
		if f.HasDimension(key) || !f.Has(key) {
			t.Errorf("%s must be a measure", key)
		}
	}
	if f.Has("orders.nope") || f.Has("status") {
		t.Error("an unknown or bare key is not a field")
	}
	if f.Has("") {
		t.Error("the empty key is not a field")
	}
}
