// Package querying holds the QuerySpec contract, the logical planner and
// the SQL compiler. Users never write SQL (spec §5.1): every query is a
// structured spec planned against the published semantic layer and compiled
// into fully parameterized SQL.
package querying

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/metrics"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

// SemanticLayer is the published semantic content a plan is built from.
type SemanticLayer struct {
	Version    int
	Models     []semantic.Model
	Dimensions []semantic.Dimension
	Measures   []semantic.Measure
	Joins      []semantic.Join
}

// MetricDefinition is a published registry metric a spec may reference by
// name instead of a semantic measure.
type MetricDefinition struct {
	Name    string `json:"name"`
	Formula string `json:"formula"`
	// Model is the name of the model the metric belongs to. A bare name in
	// its formula resolves on that model first, and the metric's output is
	// labelled on it. Empty = the query's base model.
	Model    string `json:"model,omitempty"`
	Format   string `json:"format,omitempty"`
	Decimals int    `json:"decimals,omitempty"`
}

// RowRule is one row-level policy predicate: Field Op Value. Only
// administrators author these (Phase 12); a client can never supply them.
type RowRule struct {
	Field string   `json:"field"`
	Op    FilterOp `json:"op"`
	Value any      `json:"value,omitempty"`
}

// SecurityContext is the principal's data-access context. The application
// layer resolves it from governance policies before planning; the planner
// only applies it.
type SecurityContext struct {
	PolicyVersion string    `json:"policy_version"`
	Rows          []RowRule `json:"rows,omitempty"`
	Hidden        []string  `json:"hidden,omitempty"`
}

// Principal is the actor a plan is built for.
type Principal struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

// PlanInput is everything Plan needs. The plan is a pure function of this
// value: nothing is read from clocks, maps' iteration order or the
// environment while planning.
type PlanInput struct {
	Spec      Spec
	Principal Principal
	Semantic  SemanticLayer
	// AsOf resolves relative date ranges. Pass the request time.
	AsOf time.Time
	// Location is the timezone relative ranges are resolved in. nil = UTC.
	Location *time.Location
	// Metrics are the registry metrics this spec may use. nil = none.
	Metrics map[string]MetricDefinition
	// Security is the principal's policy context. nil = no policies.
	Security *SecurityContext
	// Budget bounds the plan. A zero value means DefaultBudget.
	Budget Budget
}

// Plan runs the pipeline stages up to — not including — SQL generation.
//
//	ParseQuerySpec → NormalizeQuerySpec → ValidateQuerySpec → ResolvePrincipal
//	→ ResolveAuthorization → ResolveSemantic → ResolveSemanticFields
//	→ ResolveMetricDependencies → ResolveJoinGraph → BuildLogicalPlan
//	→ ValidateComplexityBudget → OptimizeLogicalPlan
//
// Each stage is exported so it can be tested on its own.
func Plan(in PlanInput) (*LogicalQueryPlan, error) {
	spec, err := NormalizeQuerySpec(in.Spec)
	if err != nil {
		return nil, err
	}
	if err := ValidateQuerySpec(spec); err != nil {
		return nil, err
	}
	actor, err := ResolvePrincipal(in.Principal)
	if err != nil {
		return nil, err
	}
	authorization, err := ResolveAuthorization(actor, in.Security)
	if err != nil {
		return nil, err
	}
	layer, err := ResolveSemantic(spec.Model, in.Semantic)
	if err != nil {
		return nil, err
	}
	resolved, err := ResolveSemanticFields(spec, layer)
	if err != nil {
		return nil, err
	}
	measures, err := ResolveMetricDependencies(resolved.MeasureRefs, layer, in.Metrics)
	if err != nil {
		return nil, err
	}
	needed := neededModels(layer, resolved.Dimensions, measures, spec.Filters, authorization.Rows)
	hints := map[string][]string{}
	for _, h := range spec.JoinPaths {
		hints[h.To] = h.Via
	}
	joins, err := ResolveJoinGraph(layer, needed, hints)
	if err != nil {
		return nil, err
	}
	plan, err := BuildLogicalPlan(layer, spec, resolved.Dimensions, measures, joins, authorization, in.AsOf, in.Location)
	if err != nil {
		return nil, err
	}
	if err := ValidateComplexityBudget(plan, in.Budget); err != nil {
		return nil, err
	}
	if err := OptimizeLogicalPlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// ---- ParseQuerySpec ---------------------------------------------------------

// ParseQuerySpec decodes a QuerySpec from JSON and rejects unknown fields,
// so a stored or client-supplied spec can never carry text that is silently
// ignored today and interpreted differently tomorrow.
func ParseQuerySpec(raw []byte) (Spec, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var spec Spec
	if err := dec.Decode(&spec); err != nil {
		return Spec{}, planErr(CodeInvalidSpec, "query spec is not valid: %v", err)
	}
	if dec.More() {
		return Spec{}, planErr(CodeInvalidSpec, "query spec must be a single JSON object")
	}
	return spec, nil
}

// ---- NormalizeQuerySpec -----------------------------------------------------

// NormalizeQuerySpec puts a spec in canonical form: whitespace trimmed,
// duplicates removed, filters sorted, so that two specs meaning the same
// query produce the same plan and the same cache key.
func NormalizeQuerySpec(spec Spec) (Spec, error) {
	out := Spec{Model: strings.TrimSpace(spec.Model), Limit: spec.Limit}
	if spec.Limit < 0 {
		return Spec{}, specProblem("limit", "limit must not be negative")
	}
	out.Measures = normalizeNames(spec.Measures)
	seenDims := map[string]bool{}
	for _, d := range spec.Dimensions {
		name := strings.TrimSpace(d.Name)
		grain := strings.TrimSpace(d.Grain)
		if grain == "none" {
			grain = ""
		}
		key := name + "@" + grain
		if name == "" || seenDims[key] {
			if name == "" {
				return Spec{}, specProblem("dimensions", "dimension name must not be empty")
			}
			continue
		}
		seenDims[key] = true
		out.Dimensions = append(out.Dimensions, DimensionSpec{Name: name, Grain: grain})
	}
	for _, f := range spec.Filters {
		value, err := normalizeValue(f.Value)
		if err != nil {
			return Spec{}, specProblem("filters", "filter value: %v", err)
		}
		out.Filters = append(out.Filters, FilterSpec{Field: strings.TrimSpace(f.Field), Op: f.Op, Value: value})
	}
	sort.SliceStable(out.Filters, func(i, j int) bool {
		a, b := out.Filters[i], out.Filters[j]
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		return a.Op < b.Op
	})
	out.Filters = dedupeFilters(out.Filters)
	if spec.Compare != nil {
		out.Compare = spec.Compare
	}
	seenSort := map[string]bool{}
	for _, s := range spec.Sort {
		field := strings.TrimSpace(s.Field)
		if field == "" || seenSort[field] {
			if field == "" {
				return Spec{}, specProblem("sort", "sort field must not be empty")
			}
			continue
		}
		seenSort[field] = true
		dir := SortDir(strings.TrimSpace(string(s.Dir)))
		if dir == "" {
			dir = SortAsc
		}
		out.Sort = append(out.Sort, SortSpec{Field: field, Dir: dir})
	}
	seenPath := map[string]bool{}
	for _, h := range spec.JoinPaths {
		to := strings.TrimSpace(h.To)
		if to == "" || seenPath[to] {
			continue
		}
		seenPath[to] = true
		via := make([]string, 0, len(h.Via))
		for _, v := range h.Via {
			via = append(via, strings.TrimSpace(v))
		}
		out.JoinPaths = append(out.JoinPaths, JoinPathHint{To: to, Via: via})
	}
	sort.Slice(out.JoinPaths, func(i, j int) bool { return out.JoinPaths[i].To < out.JoinPaths[j].To })
	return out, nil
}

func normalizeNames(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return []string{}
	}
	return out
}

// normalizeValue converts integers to float64 (JSON numbers decode as
// float64; Go callers may pass ints), the {"relative": "x"} object form to
// the plain string, and the rolling-window form {"relative":
// "last_n_days", "n": 30} to its canonical "last_n_days:30" string — so
// equal ranges compare equal and the plan hash sees one shape.
func normalizeValue(v any) (any, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	case float64:
		return t, nil
	case string, bool:
		return t, nil
	case []any:
		out := make([]any, 0, len(t))
		for _, item := range t {
			n, err := normalizeValue(item)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, nil
	case map[string]any:
		if rel, ok := t["relative"].(string); ok {
			switch RelativeDate(rel) {
			case RelLastNDays, RelLastNMonths:
				if len(t) != 2 {
					return nil, fmt.Errorf("a %s range needs exactly \"relative\" and \"n\"", rel)
				}
				n, ok := rollingN(t["n"], rel)
				if !ok {
					return nil, fmt.Errorf("a %s range needs a whole \"n\" of 1..%d", rel, rollingMax(rel))
				}
				return rel + ":" + strconv.Itoa(n), nil
			default:
				if len(t) == 1 {
					return rel, nil
				}
			}
		}
		return nil, fmt.Errorf("unsupported object value")
	default:
		return nil, fmt.Errorf("unsupported value of type %T", v)
	}
}

// rollingMax returns the length cap of a rolling range kind.
func rollingMax(kind string) int {
	if kind == string(RelLastNMonths) {
		return maxRollingMonths
	}
	return maxRollingDays
}

// rollingN validates the "n" of a rolling-window spec value: a whole number
// in range for the kind. JSON numbers arrive as float64; Go callers may
// pass ints.
func rollingN(raw any, kind string) (int, bool) {
	var f float64
	switch t := raw.(type) {
	case float64:
		f = t
	case int:
		f = float64(t)
	case int64:
		f = float64(t)
	default:
		return 0, false
	}
	n := int(f)
	if f != float64(n) {
		return 0, false
	}
	if n < 1 || n > rollingMax(kind) {
		return 0, false
	}
	return n, true
}

// dedupeFilters keeps the first of each identical field/op/value triple.
// It is linear in the number of filters: it runs before any size check.
func dedupeFilters(filters []FilterSpec) []FilterSpec {
	out := make([]FilterSpec, 0, len(filters))
	seen := make(map[string]bool, len(filters))
	for _, f := range filters {
		key := f.Field + "\x00" + string(f.Op) + "\x00" + valueKey(f.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

// valueKey is the canonical text of a normalized filter value.
func valueKey(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(raw)
}

// specProblem is a QuerySpec validation error that names the offending part.
func specProblem(loc, format string, args ...any) error {
	return &PlanError{Code: CodeInvalidSpec, Message: fmt.Sprintf(format, args...), Details: []ErrorDetail{{Key: "loc", Value: loc}}}
}

// ---- ValidateQuerySpec ------------------------------------------------------

// validFieldRef accepts "name" or "model.name" with identifier characters
// only. Anything else can never resolve and is rejected before any lookup.
func validFieldRef(ref string) bool {
	parts := strings.Split(ref, ".")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 128 {
			return false
		}
		for i, r := range p {
			letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
			digit := r >= '0' && r <= '9'
			if !letter && (i == 0 || !digit) {
				return false
			}
		}
	}
	return true
}

// Hard caps on the shape of a spec. They are far above any useful query and
// above the default budget; they bound the work the planner does on hostile
// input before the configured budget is evaluated.
const (
	maxSpecMeasures   = 500
	maxSpecDimensions = 200
	maxSpecFilters    = 1000
	maxSpecInValues   = 1000
	maxSpecSorts      = 100
	maxSpecJoinPaths  = 64
	maxSpecPathLength = 32
)

// ValidFieldRef reports whether ref is a well-formed field reference: "name"
// or "model.name" with identifier characters only.
func ValidFieldRef(ref string) bool { return validFieldRef(ref) }

// ValidUUID reports whether s is a canonical 8-4-4-4-12 hexadecimal UUID.
// Other domains use it to check identifiers before they reach storage.
func ValidUUID(s string) bool { return isUUID(s) }

// ValidateQuerySpec checks the spec on its own, without the semantic layer.
func ValidateQuerySpec(spec Spec) error {
	if spec.Model == "" {
		return specProblem("model", "model is required")
	}
	if len(spec.Measures)+len(spec.Dimensions) == 0 {
		return specProblem("measures", "at least one measure or dimension is required")
	}
	for _, c := range []struct {
		loc   string
		count int
		max   int
	}{
		{"measures", len(spec.Measures), maxSpecMeasures},
		{"dimensions", len(spec.Dimensions), maxSpecDimensions},
		{"filters", len(spec.Filters), maxSpecFilters},
		{"sort", len(spec.Sort), maxSpecSorts},
		{"join_paths", len(spec.JoinPaths), maxSpecJoinPaths},
	} {
		if c.count > c.max {
			return specProblem(c.loc, "at most %d entries are allowed in %s", c.max, c.loc)
		}
	}
	for _, m := range spec.Measures {
		if !validFieldRef(m) {
			return specProblem("measures", "invalid measure reference %q", m)
		}
	}
	for _, d := range spec.Dimensions {
		if !validFieldRef(d.Name) {
			return specProblem("dimensions", "invalid dimension reference %q", d.Name)
		}
		if d.Grain != "" && !semantic.ValidGrain(semantic.TimeGrain(d.Grain)) {
			return specProblem("dimensions", "invalid grain %q on %q", d.Grain, d.Name)
		}
	}
	for i, f := range spec.Filters {
		loc := fmt.Sprintf("filters[%d]", i)
		if !validFieldRef(f.Field) {
			return specProblem(loc, "invalid filter field %q", f.Field)
		}
		if err := validateFilterValue(f, loc); err != nil {
			return err
		}
	}
	for i, s := range spec.Sort {
		if !validFieldRef(s.Field) {
			return specProblem(fmt.Sprintf("sort[%d]", i), "invalid sort field %q", s.Field)
		}
		if s.Dir != SortAsc && s.Dir != SortDesc {
			return specProblem(fmt.Sprintf("sort[%d]", i), "invalid sort direction %q", s.Dir)
		}
	}
	for _, h := range spec.JoinPaths {
		if !validFieldRef(h.To) || len(h.Via) == 0 {
			return specProblem("join_paths", "an explicit join path needs a target model and a non-empty via list")
		}
		if len(h.Via) > maxSpecPathLength {
			return specProblem("join_paths", "an explicit join path to %q may have at most %d hops", h.To, maxSpecPathLength)
		}
		for _, v := range h.Via {
			model, _, _ := strings.Cut(v, "#")
			if !validFieldRef(model) {
				return specProblem("join_paths", "invalid model %q in an explicit join path", v)
			}
		}
	}
	return nil
}

// validateFilterValue checks the operator and the shape of its value. loc
// names the filter in the error.
func validateFilterValue(f FilterSpec, loc string) error {
	has := func() bool { return f.Value != nil }
	switch f.Op {
	case OpEq, OpNeq:
		if !has() || !isScalar(f.Value) {
			return specProblem(loc, "filter %q: %s requires exactly one value", f.Field, f.Op)
		}
	case OpIn, OpNotIn:
		items, ok := f.Value.([]any)
		if !ok || len(items) == 0 {
			return specProblem(loc, "filter %q: %s requires a non-empty array", f.Field, f.Op)
		}
		if len(items) > maxSpecInValues {
			return specProblem(loc, "filter %q: %s takes at most %d values", f.Field, f.Op, maxSpecInValues)
		}
		for _, item := range items {
			if !isScalar(item) {
				return specProblem(loc, "filter %q: %s requires scalar values", f.Field, f.Op)
			}
		}
	case OpContains, OpStartsWith:
		if s, ok := f.Value.(string); !ok || s == "" {
			return specProblem(loc, "filter %q: %s requires a non-empty string", f.Field, f.Op)
		}
	case OpIsNull, OpNotNull, OpIsTrue, OpIsFalse:
		if has() && f.Value != false {
			return specProblem(loc, "filter %q: %s takes no value", f.Field, f.Op)
		}
	case OpGt, OpGte, OpLt, OpLte:
		if !has() || !isScalar(f.Value) {
			return specProblem(loc, "filter %q: %s requires exactly one value", f.Field, f.Op)
		}
	case OpBefore, OpAfter:
		s, ok := f.Value.(string)
		if !ok || !isTime(s) {
			return specProblem(loc, "filter %q: %s requires an ISO date or datetime", f.Field, f.Op)
		}
	case OpBetween:
		items, ok := f.Value.([]any)
		if !ok || len(items) != 2 {
			return specProblem(loc, "filter %q: between requires [from, to]", f.Field)
		}
		for _, item := range items {
			s, ok := item.(string)
			if !ok || !isTime(s) {
				return specProblem(loc, "filter %q: between requires ISO date or datetime strings", f.Field)
			}
		}
	case OpRelative:
		s, ok := f.Value.(string)
		if !ok || !ValidRelative(RelativeDate(s)) {
			return specProblem(loc, "filter %q: invalid relative range %q", f.Field, fmt.Sprint(f.Value))
		}
	default:
		return specProblem(loc, "filter %q: unsupported operator %q", f.Field, f.Op)
	}
	return nil
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, float64, int, int64:
		return true
	}
	return false
}

func isTime(s string) bool {
	for _, layout := range []string{time.RFC3339, "2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if _, err := time.Parse(layout, s); err == nil {
			return true
		}
	}
	return false
}

// ---- ResolvePrincipal -------------------------------------------------------

// ResolvePrincipal turns the request's principal into an authorization
// actor. An unidentified or unknown principal is refused here, before any
// data is touched.
func ResolvePrincipal(p Principal) (authz.Actor, error) {
	if !isUUID(p.ID) {
		return authz.Actor{}, planErr(CodeForbidden, "the request has no identified principal")
	}
	role, ok := authz.ParseRole(p.Role)
	if !ok {
		return authz.Actor{}, planErr(CodeForbidden, "role %q may not run queries", p.Role)
	}
	return authz.Actor{ID: p.ID, Role: role}, nil
}

func isUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// ---- ResolveAuthorization ---------------------------------------------------

// Authorization is what the principal is allowed to do with data: the
// capability to query, plus the row rules and hidden fields resolved from
// governance policies.
type Authorization struct {
	Principal     authz.Actor
	PolicyVersion string
	Rows          []RowRule
	Hidden        []string
}

// ResolveAuthorization checks the query capability and adopts the security
// context. The context must be self-consistent: rules require a policy
// version, so a cached result can be keyed by it.
func ResolveAuthorization(actor authz.Actor, security *SecurityContext) (Authorization, error) {
	if !authz.Decide(authz.ResourceQuery, authz.ActionRun, actor, authz.NotApplicable) {
		return Authorization{}, planErr(CodeForbidden, "this role may not run queries")
	}
	out := Authorization{Principal: actor}
	if security == nil {
		return out, nil
	}
	if (len(security.Rows) > 0 || len(security.Hidden) > 0) && strings.TrimSpace(security.PolicyVersion) == "" {
		return Authorization{}, planErr(CodeForbidden, "row or column policies require a policy version")
	}
	out.PolicyVersion = security.PolicyVersion
	out.Rows = append([]RowRule(nil), security.Rows...)
	out.Hidden = append([]string(nil), security.Hidden...)
	sort.Strings(out.Hidden)
	return out, nil
}

// HiddenSet returns the hidden field keys as a set.
func (a Authorization) HiddenSet() map[string]bool {
	set := make(map[string]bool, len(a.Hidden))
	for _, h := range a.Hidden {
		set[h] = true
	}
	return set
}

// ---- ResolveSemantic --------------------------------------------------------

// FieldKind distinguishes dimensions from measures.
type FieldKind string

// Field kinds.
const (
	KindDimension FieldKind = "dimension"
	KindMeasure   FieldKind = "measure"
)

type layerField struct {
	ref     FieldRef
	kind    FieldKind
	measure semantic.Measure
}

// ResolvedLayer is the canonical form of a published semantic layer rooted
// at one base model. It is order-insensitive: the same content in a
// different row order yields the same layer and therefore the same plan.
type ResolvedLayer struct {
	version int
	base    semantic.Model
	models  []semantic.Model
	fields  map[string]layerField
	joins   []JoinEdge
	tables  map[string]semantic.Model // model name → model
}

// ResolveSemantic validates and canonicalizes the published layer for a
// base model.
func ResolveSemantic(baseName string, layer SemanticLayer) (*ResolvedLayer, error) {
	if len(layer.Models) == 0 {
		return nil, planErr(CodeUnknownModel, "this semantic version has no models")
	}
	byID := make(map[string]semantic.Model, len(layer.Models))
	byName := map[string]bool{}
	var base *semantic.Model
	models := append([]semantic.Model(nil), layer.Models...)
	sort.Slice(models, func(i, j int) bool { return models[i].Name < models[j].Name })
	for _, m := range models {
		if !validFieldRef(m.Name) {
			return nil, planErr(CodeInvalidLayer, "model name %q is not a valid identifier", m.Name)
		}
		if byName[m.Name] {
			return nil, planErr(CodeInvalidLayer, "model name %q is declared twice", m.Name)
		}
		byName[m.Name] = true
		if _, err := quotedQualified(m.TableSchema, m.TableName); err != nil {
			return nil, planErr(CodeInvalidLayer, "model %q has an invalid table reference", m.Name)
		}
		byID[m.ID] = m
		if m.Name == baseName {
			b := m
			base = &b
		}
	}
	if base == nil {
		return nil, planErr(CodeUnknownModel, "unknown model %q", baseName)
	}

	out := &ResolvedLayer{
		version: layer.Version, base: *base, models: models,
		fields: map[string]layerField{}, tables: map[string]semantic.Model{},
	}
	for _, m := range models {
		out.tables[m.Name] = m
	}
	seenNames := map[string]bool{} // model.name across dimensions and measures
	for _, d := range layer.Dimensions {
		model, ok := byID[d.ModelID]
		if !ok {
			continue // orphan from a deleted model
		}
		if d.Hidden {
			continue
		}
		if !validFieldRef(d.Name) {
			return nil, planErr(CodeInvalidLayer, "dimension name %q is not a valid identifier", d.Name)
		}
		key := model.Name + "." + d.Name
		if seenNames[key] {
			return nil, planErr(CodeInvalidLayer, "field %q is declared twice", key)
		}
		seenNames[key] = true
		if _, err := quoteIdent(d.Column); err != nil {
			return nil, planErr(CodeInvalidLayer, "dimension %q has an invalid column", key)
		}
		switch d.Type {
		case semantic.FieldString, semantic.FieldNumber, semantic.FieldBool, semantic.FieldTime:
		default:
			return nil, planErr(CodeInvalidLayer, "dimension %q has unknown type %q", key, d.Type)
		}
		out.fields[key] = layerField{ref: FieldRef{Model: model.Name, Name: d.Name, Column: d.Column, Type: d.Type}, kind: KindDimension}
	}
	for _, m := range layer.Measures {
		model, ok := byID[m.ModelID]
		if !ok || m.Hidden {
			continue
		}
		if !validFieldRef(m.Name) {
			return nil, planErr(CodeInvalidLayer, "measure name %q is not a valid identifier", m.Name)
		}
		key := model.Name + "." + m.Name
		if seenNames[key] {
			return nil, planErr(CodeInvalidLayer, "field %q is declared twice", key)
		}
		seenNames[key] = true
		if err := m.Validate(); err != nil {
			return nil, planErr(CodeInvalidExpression, "measure %q is invalid: %v", key, err)
		}
		if m.Agg != "" && m.Agg != semantic.AggCount {
			if _, err := quoteIdent(m.Column); err != nil {
				return nil, planErr(CodeInvalidLayer, "measure %q has an invalid column", key)
			}
		}
		out.fields[key] = layerField{ref: FieldRef{Model: model.Name, Name: m.Name, Column: m.Column}, kind: KindMeasure, measure: m}
	}
	for _, j := range layer.Joins {
		from, okFrom := byID[j.ModelID]
		to, okTo := byID[j.ToModelID]
		if !okFrom || !okTo {
			continue // relationships of deleted models are not part of the layer
		}
		out.joins = append(out.joins, JoinEdge{
			ID: j.ID, FromModel: from.Name, ToModel: to.Name, Type: j.Type,
			Cardinality: j.Cardinality, FromColumn: j.FromColumn, ToColumn: j.ToColumn,
		})
	}
	return out, nil
}

// BaseModel is the model the query is rooted at.
func (l *ResolvedLayer) BaseModel() string { return l.base.Name }

// Base is the root model.
func (l *ResolvedLayer) Base() semantic.Model { return l.base }

// Version is the semantic version number.
func (l *ResolvedLayer) Version() int { return l.version }

// Model returns a joined model by name.
func (l *ResolvedLayer) Model(name string) (semantic.Model, bool) {
	m, ok := l.tables[name]
	return m, ok
}

// ModelNames lists every model, sorted.
func (l *ResolvedLayer) ModelNames() []string {
	out := make([]string, 0, len(l.models))
	for _, m := range l.models {
		out = append(out, m.Name)
	}
	return out
}

// joinEdges returns the relationships of the layer in canonical order.
func (l *ResolvedLayer) joinEdges() []JoinEdge {
	edges := append([]JoinEdge(nil), l.joins...)
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges
}

// lookup resolves "model.name", or a bare name when it identifies exactly
// one field: a field of the base model, or a uniquely named joined field.
func (l *ResolvedLayer) lookup(ref string) (layerField, error) {
	if f, ok := l.fields[ref]; ok {
		return f, nil
	}
	if strings.Contains(ref, ".") {
		return layerField{}, planErr(CodeUnknownField, "unknown field %q", ref)
	}
	if f, ok := l.fields[l.base.Name+"."+ref]; ok {
		return f, nil
	}
	candidates := l.matching(ref, "")
	if len(candidates) == 1 {
		return l.fields[candidates[0]], nil
	}
	if len(candidates) > 1 {
		return layerField{}, ambiguousField(ref, candidates)
	}
	return layerField{}, planErr(CodeUnknownField, "unknown field %q", ref)
}

// matching lists the sorted "model.name" keys whose name part is name. kind
// narrows the search to dimensions or measures; empty accepts both.
func (l *ResolvedLayer) matching(name string, kind FieldKind) []string {
	var out []string
	for k, f := range l.fields {
		if (kind == "" || f.kind == kind) && strings.HasSuffix(k, "."+name) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// ---- ResolveSemanticFields --------------------------------------------------

// ResolvedFields are the spec's references resolved against the layer.
type ResolvedFields struct {
	Dimensions  []DimensionNode
	MeasureRefs []string // keys in "model.name" form, or registry metric names
}

// ResolveSemanticFields resolves dimensions and checks that measures are
// measures. Measure bodies are resolved by ResolveMetricDependencies.
func ResolveSemanticFields(spec Spec, layer *ResolvedLayer) (ResolvedFields, error) {
	out := ResolvedFields{Dimensions: []DimensionNode{}}
	for _, d := range spec.Dimensions {
		f, err := layer.lookup(d.Name)
		if err != nil {
			return out, err
		}
		if f.kind != KindDimension {
			return out, planErr(CodeUnknownField, "%q is a measure, not a dimension", d.Name)
		}
		if d.Grain != "" && f.ref.Type != semantic.FieldTime {
			return out, planErr(CodeInvalidSpec, "grain is only valid on time dimensions (%q is %s)", d.Name, f.ref.Type)
		}
		out.Dimensions = append(out.Dimensions, DimensionNode{Field: f.ref, Grain: d.Grain, Label: outputLabel(f.ref.Model, f.ref.Name, d.Grain)})
	}
	for _, name := range spec.Measures {
		f, err := layer.lookup(name)
		if err != nil {
			// Not a semantic field: it may be a registry metric, checked
			// by ResolveMetricDependencies. An ambiguous bare name is not
			// passed on: no metric can settle which field was meant.
			if asCode(err) == CodeUnknownField && !isAmbiguous(err) {
				out.MeasureRefs = append(out.MeasureRefs, name)
				continue
			}
			return out, err
		}
		if f.kind != KindMeasure {
			return out, planErr(CodeUnknownField, "%q is a dimension, not a measure", name)
		}
		out.MeasureRefs = append(out.MeasureRefs, f.ref.Key())
	}
	return out, nil
}

func asCode(err error) ErrorCode {
	code, _ := AsPlanCode(err)
	return code
}

// isAmbiguous reports whether err says a bare name matches several fields.
func isAmbiguous(err error) bool {
	var pe *PlanError
	if !errors.As(err, &pe) {
		return false
	}
	for _, d := range pe.Details {
		if d.Key == "candidates" {
			return true
		}
	}
	return false
}

// ---- ResolveMetricDependencies ---------------------------------------------

// ResolveMetricDependencies turns requested measures and registry metrics
// into measure nodes with fully expanded, cycle-free expression trees.
//
// The DSL only has bare names. A name in a formula resolves on the formula's
// own model first, then as a uniquely named measure of the semantic version,
// then as a registry metric — so a measure shadows a metric of the same
// name. References are resolved here and handed to the metric dependency
// graph, which orders them and rejects cycles; a cycle or an unknown
// reference is therefore reported before anything is rendered.
func ResolveMetricDependencies(requested []string, layer *ResolvedLayer, catalog map[string]MetricDefinition) ([]MeasureNode, error) {
	if len(requested) == 0 {
		return []MeasureNode{}, nil
	}
	r := &metricResolver{
		layer: layer, catalog: catalog,
		refs: map[string][]string{}, leaves: map[string]bool{},
		simple: map[string]semantic.Measure{}, visited: map[string]bool{},
	}
	keys := r.canonical(requested)
	for _, key := range keys {
		if err := r.discover(key); err != nil {
			return nil, err
		}
	}
	// Every unknown reference was reported by discover; the graph can only
	// fail on a cycle from here.
	order, err := metrics.NewDependencyGraphFromRefs(r.refs, r.leafKeys()).ResolveOrder(keys)
	if err != nil {
		return nil, planErr(CodeMetricCycle, "measures and metrics reference each other in a cycle: %v", err)
	}
	// Leaves first (sorted), then formulas in dependency order.
	r.nodes = make(map[string]MeasureNode, len(order)+len(r.leaves))
	for _, key := range r.leafKeys() {
		node, err := r.build(key)
		if err != nil {
			return nil, err
		}
		r.nodes[key] = node
	}
	for _, key := range order {
		node, err := r.build(key)
		if err != nil {
			return nil, err
		}
		r.nodes[key] = node
	}
	out := make([]MeasureNode, 0, len(keys))
	for _, key := range keys {
		node, ok := r.nodes[key]
		if !ok {
			return nil, planErr(CodeUnknownField, "%q is neither a measure of this semantic version nor a published metric", key)
		}
		out = append(out, node)
	}
	return out, nil
}

// metricDef is one node of the dependency closure: a plain aggregate, a
// derived measure or a registry metric.
type metricDef struct {
	formula  string // empty for a plain aggregate
	field    layerField
	metric   bool // a registry metric rather than a semantic measure
	owner    string
	format   string
	decimals int
}

type metricResolver struct {
	layer   *ResolvedLayer
	catalog map[string]MetricDefinition
	refs    map[string][]string // resolved references of each formula
	leaves  map[string]bool     // plain aggregate keys
	simple  map[string]semantic.Measure
	visited map[string]bool
	nodes   map[string]MeasureNode
}

func (r *metricResolver) leafKeys() []string {
	out := make([]string, 0, len(r.leaves))
	for k := range r.leaves {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *metricResolver) definition(key string) (metricDef, bool) {
	if def, ok := r.catalog[key]; ok {
		owner := def.Model
		if owner == "" {
			owner = r.layer.BaseModel()
		}
		return metricDef{formula: def.Formula, metric: true, owner: owner, format: def.Format, decimals: def.Decimals}, true
	}
	if f, ok := r.layer.fields[key]; ok && f.kind == KindMeasure {
		return metricDef{formula: f.measure.Derived, field: f, owner: f.ref.Model, format: f.measure.Format, decimals: f.measure.Decimals}, true
	}
	return metricDef{}, false
}

// canonical maps each requested name to its key: a measure's "model.name",
// or the name itself when it is a registry metric or resolves to nothing
// (which discover reports). A semantic measure shadows a metric of the same
// name.
func (r *metricResolver) canonical(names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if f, err := r.layer.lookup(name); err == nil && f.kind == KindMeasure {
			out = append(out, f.ref.Key())
			continue
		}
		out = append(out, name)
	}
	return out
}

// discover walks the dependency closure of key, resolving every formula
// reference to its canonical key. Each key is visited once; cycles are left
// to the dependency graph, which reports them deterministically.
func (r *metricResolver) discover(key string) error {
	if r.visited[key] {
		return nil
	}
	def, ok := r.definition(key)
	if !ok {
		if candidates := r.layer.matching(key, ""); len(candidates) > 1 {
			return ambiguousField(key, candidates)
		}
		return planErr(CodeUnknownField, "%q is neither a measure of this semantic version nor a published metric", key)
	}
	r.visited[key] = true
	if def.formula == "" {
		if def.metric {
			return planErr(CodeInvalidExpression, "metric %q has no formula", key)
		}
		r.simple[key] = def.field.measure
		r.leaves[key] = true
		return nil
	}
	node, err := semantic.ParseExpression(def.formula)
	if err != nil {
		return planErr(CodeInvalidExpression, "%q is invalid: %v", key, err)
	}
	var names []string
	collectIdents(node, &names)
	for _, name := range names {
		child, err := r.resolveRef(name, def.owner)
		if err != nil {
			return err
		}
		if !containsString(r.refs[key], child) {
			r.refs[key] = append(r.refs[key], child)
		}
	}
	for _, child := range r.refs[key] {
		if err := r.discover(child); err != nil {
			return err
		}
	}
	return nil
}

// resolveRef maps a name inside a formula to its canonical key: a measure of
// the formula's own model, else a uniquely named measure, else a metric.
func (r *metricResolver) resolveRef(name, owner string) (string, error) {
	if f, ok := r.layer.fields[owner+"."+name]; ok {
		if f.kind != KindMeasure {
			return "", planErr(CodeIncompatibleAgg, "a formula cannot reference %q: it is a dimension", name)
		}
		return f.ref.Key(), nil
	}
	switch candidates := r.layer.matching(name, KindMeasure); len(candidates) {
	case 0:
	case 1:
		return candidates[0], nil
	default:
		return "", ambiguousField(name, candidates)
	}
	if r.isMetric(name) {
		return name, nil
	}
	return "", planErr(CodeUnknownField, "a formula references unknown measure or metric %q", name)
}

// isMetric reports whether key names a registry metric.
func (r *metricResolver) isMetric(key string) bool {
	_, ok := r.catalog[key]
	return ok
}

// build creates the node for a key whose dependencies are already built.
func (r *metricResolver) build(key string) (MeasureNode, error) {
	def, ok := r.definition(key)
	if !ok {
		return MeasureNode{}, planErr(CodeUnknownField, "unknown field %q", key)
	}
	if def.formula == "" {
		m := def.field.measure
		return MeasureNode{
			Field: FieldRef{Model: def.field.ref.Model, Name: m.Name, Column: m.Column},
			Agg:   string(m.Agg), Format: m.Format, Decimals: m.Decimals,
			Label: outputLabel(def.field.ref.Model, m.Name, ""),
		}, nil
	}
	node, err := semantic.ParseExpression(def.formula)
	if err != nil {
		return MeasureNode{}, planErr(CodeInvalidExpression, "%q is invalid: %v", key, err)
	}
	expr, err := r.expand(node, def.owner)
	if err != nil {
		return MeasureNode{}, err
	}
	// A derived measure is labelled on its model; a registry metric on the
	// model it belongs to.
	ref := FieldRef{Model: def.owner, Name: key}
	if !def.metric {
		ref = FieldRef{Model: def.field.ref.Model, Name: def.field.measure.Name}
	}
	return MeasureNode{Field: ref, Derived: expr, Format: def.format, Decimals: def.decimals, Label: outputLabel(ref.Model, ref.Name, "")}, nil
}

// expand converts a DSL tree into a plan expression whose leaves are plain
// aggregates. A derived child is inlined.
func (r *metricResolver) expand(node semantic.ExprNode, owner string) (*Expr, error) {
	switch t := node.(type) {
	case semantic.ExprNumber:
		return &Expr{Kind: ExprNum, Number: t.Value}, nil
	case semantic.ExprUnary:
		x, err := r.expand(t.Operand, owner)
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprNeg, X: x}, nil
	case semantic.ExprBinary:
		x, err := r.expand(t.Left, owner)
		if err != nil {
			return nil, err
		}
		y, err := r.expand(t.Right, owner)
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: opKind(t.Op), X: x, Y: y}, nil
	case semantic.ExprIdent:
		childKey, err := r.resolveRef(t.Name, owner)
		if err != nil {
			return nil, err
		}
		child, ok := r.nodes[childKey]
		if !ok || child.Derived == nil && child.Agg == "" {
			return nil, planErr(CodeInvalidExpression, "a formula references %q, which could not be resolved", t.Name)
		}
		if child.Derived != nil {
			return child.Derived, nil
		}
		// A leaf inside an expression carries no output metadata of its own.
		leaf := child
		leaf.Label, leaf.Format, leaf.Decimals = "", "", 0
		return &Expr{Kind: ExprAgg, Agg: &leaf}, nil
	default:
		return nil, planErr(CodeInvalidExpression, "unsupported expression node")
	}
}

func opKind(op byte) string {
	switch op {
	case '+':
		return ExprAdd
	case '-':
		return ExprSub
	case '*':
		return ExprMul
	default:
		return ExprDiv
	}
}

// collectIdents lists the identifiers of a DSL tree in reading order.
func collectIdents(node semantic.ExprNode, out *[]string) {
	switch t := node.(type) {
	case semantic.ExprIdent:
		*out = append(*out, t.Name)
	case semantic.ExprUnary:
		collectIdents(t.Operand, out)
	case semantic.ExprBinary:
		collectIdents(t.Left, out)
		collectIdents(t.Right, out)
	}
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// ambiguousField is the error for a bare name that identifies several fields.
func ambiguousField(name string, candidates []string) error {
	labels := make([]any, 0, len(candidates))
	for _, c := range candidates {
		labels = append(labels, c)
	}
	return planErrDetail(CodeUnknownField, "%q matches several fields; qualify it as model.name", []any{"field", name, "candidates", labels}, name)
}

// ---- ResolveJoinGraph -------------------------------------------------------

// ResolveJoinGraph builds the relationship graph for the base model and
// resolves one path to every model the query touches.
func ResolveJoinGraph(layer *ResolvedLayer, needed []string, hints map[string][]string) (*JoinSet, error) {
	graph, err := NewJoinGraph(layer.BaseModel(), layer.ModelNames(), layer.joinEdges())
	if err != nil {
		return nil, err
	}
	set, err := graph.Resolve(needed, hints)
	if err != nil {
		return nil, err
	}
	// Decorate each step with the physical table of the joined model.
	for i := range set.Steps {
		if m, ok := layer.Model(set.Steps[i].ToModel); ok {
			set.Steps[i].ToSchema, set.Steps[i].ToTable = m.TableSchema, m.TableName
		}
	}
	return set, nil
}

// neededModels lists the models referenced by any part of the query:
// dimensions, measure leaves, user filters and row policies.
func neededModels(layer *ResolvedLayer, dims []DimensionNode, measures []MeasureNode, filters []FilterSpec, rules []RowRule) []string {
	base := layer.BaseModel()
	seen := map[string]bool{}
	var out []string
	add := func(ref string) {
		f, err := layer.lookup(ref)
		if err != nil || f.ref.Model == base || seen[f.ref.Model] {
			return // unknown or ambiguous fields are reported when built
		}
		seen[f.ref.Model] = true
		out = append(out, f.ref.Model)
	}
	for _, d := range dims {
		if d.Field.Model != base && !seen[d.Field.Model] {
			seen[d.Field.Model] = true
			out = append(out, d.Field.Model)
		}
	}
	for _, m := range measures {
		if m.Derived != nil {
			for _, model := range modelsInExpr(m.Derived) {
				if model != base && !seen[model] {
					seen[model] = true
					out = append(out, model)
				}
			}
			continue
		}
		if m.Field.Model != base && !seen[m.Field.Model] {
			seen[m.Field.Model] = true
			out = append(out, m.Field.Model)
		}
	}
	for _, f := range filters {
		add(f.Field)
	}
	for _, r := range rules {
		add(r.Field)
	}
	sort.Strings(out)
	return out
}

func modelsInExpr(e *Expr) []string {
	var out []string
	var walk func(*Expr)
	walk = func(n *Expr) {
		if n == nil {
			return
		}
		if n.Kind == ExprAgg && n.Agg != nil {
			out = append(out, n.Agg.Field.Model)
		}
		walk(n.X)
		walk(n.Y)
	}
	walk(e)
	return out
}

// ---- BuildLogicalPlan -------------------------------------------------------

// BuildLogicalPlan assembles the plan and enforces the semantic rules that
// need every resolved part: fan-out, aggregation misuse, field typing,
// restrictions, relative time and sort validity.
func BuildLogicalPlan(layer *ResolvedLayer, spec Spec, dims []DimensionNode, measures []MeasureNode, joins *JoinSet, auth Authorization, asOf time.Time, loc *time.Location) (*LogicalQueryPlan, error) {
	base := layer.Base()
	plan := &LogicalQueryPlan{
		PlanVersion:     PlanVersion,
		SemanticVersion: layer.Version(),
		BaseModel:       base.Name,
		Scan:            ScanNode{Model: base.Name, Schema: base.TableSchema, Table: base.TableName},
		Joins:           append([]JoinStep{}, joins.Steps...),
		Dimensions:      append([]DimensionNode{}, dims...),
		Measures:        append([]MeasureNode{}, measures...),
		Filters:         []FilterNode{},
		Sort:            []SortNode{},
		Diagnostics:     []Diagnostic{},
	}
	plan.Diagnostics = append(plan.Diagnostics, joins.Diagnostics()...)
	if joins.Alternatives > 0 {
		plan.Diagnostics = append(plan.Diagnostics, diag("longer_join_paths_ignored", "info",
			"%d longer join path(s) exist and were not used", joins.Alternatives))
	}

	// Fan-out: a one_to_many hop multiplies the rows of everything joined
	// before it, inflating every aggregate except COUNT(DISTINCT …).
	if step, fanOut := joins.FanOut(); fanOut {
		if what, sensitive := plan.HasFanOutSensitiveAggregate(); sensitive {
			return nil, planErrDetail(CodeFanOut,
				"the relationship %s is %s: it would duplicate rows and inflate %s; only count_distinct measures are unaffected",
				[]any{"relationship", step.Edge.ID, "from", step.FromModel, "to", step.ToModel, "measure", what},
				step.label(), step.Cardinality, what)
		}
		plan.Diagnostics = append(plan.Diagnostics, diag("fan_out_distinct_only", "info",
			"relationship %s → %s is one_to_many; only count_distinct measures are exact across it", step.FromModel, step.ToModel))
	}

	// User filters, then policy predicates.
	loc = orUTC(loc)
	for _, f := range spec.Filters {
		node, timeOp, err := buildFilter(layer, f, asOf, loc)
		if err != nil {
			return nil, err
		}
		plan.Filters = append(plan.Filters, node)
		if timeOp != nil {
			plan.TimeOps = append(plan.TimeOps, *timeOp)
		}
	}
	// Period comparison (SEM-13): the query's one user time range is
	// shifted and a second plan runs over it. More (or zero) ranges make
	// the shift ambiguous and are refused; policy predicates are not user
	// ranges and are never compared.
	if spec.Compare != nil && spec.Compare.Type != "" {
		if !ValidComparison(spec.Compare.Type) {
			return nil, planErr(CodeInvalidSpec, "unknown comparison %q", string(spec.Compare.Type))
		}
		type timeRange struct {
			index int
			op    TimeOperation
		}
		var ranges []timeRange
		for i, op := range plan.TimeOps {
			if op.Op == OpRelative || op.Op == OpBetween {
				ranges = append(ranges, timeRange{i, op})
			}
		}
		if len(ranges) == 0 {
			return nil, planErr(CodeInvalidSpec, "a comparison needs a time range: add one relative or between filter on a time dimension")
		}
		if len(ranges) > 1 {
			return nil, planErr(CodeInvalidSpec, "a comparison shifts the query's one time range; this query has %d", len(ranges))
		}
		// parseBound reads one bound: (instant, isDateOnly, parsed).
		parseBound := func(s string) (time.Time, bool, bool) {
			if day, err := time.Parse("2006-01-02", s); err == nil {
				return day, true, true
			}
			if instant, err := time.Parse(time.RFC3339, s); err == nil {
				return instant, false, true
			}
			return time.Time{}, false, false
		}
		from, fromIsDayOnly, _ := parseBound(ranges[0].op.From)
		to, _, toParsed := parseBound(ranges[0].op.To)
		_, _, fromParsed := parseBound(ranges[0].op.From)
		if !fromParsed || !toParsed {
			return nil, planErr(CodeInvalidSpec, "the time range %q cannot be compared: its bounds do not parse", ranges[0].op.Field.Key())
		}
		var from2, to2 time.Time
		switch spec.Compare.Type {
		case ComparePreviousPeriod:
			shift := to.Sub(from)
			from2, to2 = from.Add(-shift), from
		case ComparePreviousMonth:
			from2, to2 = from.AddDate(0, -1, 0), to.AddDate(0, -1, 0)
		case ComparePreviousQuarter:
			from2, to2 = from.AddDate(0, -3, 0), to.AddDate(0, -3, 0)
		case ComparePreviousYear:
			from2, to2 = from.AddDate(-1, 0, 0), to.AddDate(-1, 0, 0)
		}
		// The shifted bounds keep the shape of the original: a date-only
		// range compares against date-only bounds.
		format := func(t time.Time) string {
			if fromIsDayOnly {
				return t.Format("2006-01-02")
			}
			return t.Format(time.RFC3339)
		}
		plan.Comparison = &ComparisonPlan{
			Type:        spec.Compare.Type,
			TimeOpIndex: ranges[0].index,
			From:        format(from2),
			To:          format(to2),
		}
	}

	hidden := auth.HiddenSet()
	if len(auth.Rows) > 0 || len(hidden) > 0 {
		plan.Restrictions = &ColumnRestriction{PolicyVersion: auth.PolicyVersion, Hidden: append([]string{}, auth.Hidden...)}
	}
	if len(auth.Rows) > 0 {
		plan.Security = &SecurityPredicate{PolicyVersion: auth.PolicyVersion, Predicates: []FilterNode{}}
		for _, rule := range auth.Rows {
			node, timeOp, err := buildFilter(layer, FilterSpec(rule), asOf, loc)
			if err != nil {
				// A stored policy that no longer applies is the
				// administrator's problem, not the requester's: the message
				// says what to do, the details say what is wrong.
				return nil, planErrDetail(CodePolicyBroken,
					"a row policy that applies to you cannot be applied to this query; an administrator must fix it",
					[]any{"field", rule.Field, "op", rule.Op, "reason", err.Error()})
			}
			node.Source = "policy"
			if timeOp != nil {
				plan.TimeOps = append(plan.TimeOps, *timeOp)
			}
			plan.Security.Predicates = append(plan.Security.Predicates, node)
		}
	}

	// Column restrictions: a hidden field may not be selected, filtered,
	// sorted, or feed an aggregate.
	used := map[string]bool{}
	for _, d := range plan.Dimensions {
		used[d.Field.Key()] = true
	}
	for _, m := range plan.Measures {
		for _, key := range leavesOf(m) {
			used[key] = true
		}
	}
	for _, f := range plan.Filters {
		used[f.Field.Key()] = true
	}
	// Policy predicates are not in `used`: a row policy may filter on a
	// column the principal cannot see.
	restricted := sortedIntersection(used, hidden)
	if len(restricted) > 0 {
		return nil, planErrDetail(CodeRestrictedField, "this query uses fields you do not have access to: %s",
			[]any{"fields", restricted}, strings.Join(restricted, ", "))
	}

	// Sort keys must be outputs of this query.
	labels := map[string]string{} // field key → label (a dimension carries its grain)
	for _, d := range plan.Dimensions {
		labels[d.Field.Key()] = d.Label
	}
	for _, m := range plan.Measures {
		if m.Derived == nil {
			labels[m.Field.Key()] = m.Label
		}
	}
	for _, s := range spec.Sort {
		f, err := layer.lookup(s.Field)
		if err != nil {
			return nil, err
		}
		label, ok := labels[f.ref.Key()]
		if !ok {
			return nil, planErr(CodeInvalidSpec, "sort field %q must be selected as a dimension or measure", s.Field)
		}
		plan.Sort = append(plan.Sort, SortNode{Label: label, Desc: s.Dir == SortDesc})
	}
	plan.Limit = spec.Limit
	return plan, nil
}

func orUTC(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}

// buildFilter resolves one filter against the layer, checks that the
// operator fits the field type, and resolves relative ranges.
//
// The value's shape is checked here for every filter, not only for the
// client's: a row policy comes from storage, and a malformed one must be
// refused, never panic or silently widen.
func buildFilter(layer *ResolvedLayer, f FilterSpec, asOf time.Time, loc *time.Location) (FilterNode, *TimeOperation, error) {
	if err := validateFilterValue(f, "row policy"); err != nil {
		return FilterNode{}, nil, err
	}
	field, err := layer.lookup(f.Field)
	if err != nil {
		return FilterNode{}, nil, err
	}
	if field.kind != KindDimension {
		return FilterNode{}, nil, planErr(CodeIncompatibleAgg,
			"filters apply to dimensions, not measures: %q is a measure (filtering aggregated results is not supported)", f.Field)
	}
	if err := operatorFitsType(field.ref.Type, f.Op, f.Value); err != nil {
		return FilterNode{}, nil, err
	}
	node := FilterNode{Field: field.ref, Op: f.Op, Source: "user"}
	var timeOp *TimeOperation
	switch f.Op {
	case OpIn, OpNotIn:
		node.Values = append([]any{}, f.Value.([]any)...)
	case OpBetween:
		node.Values = betweenBounds(f.Value.([]any))
		// A date-only upper bound means "through the end of that day" and
		// is widened to the next day; the compiled range is half-open.
		from, to, widened := widenDateOnly(node.Values[0], node.Values[1])
		if widened {
			node.Values = []any{from, to}
		}
		// Every user time range is recorded, widened or not: a period
		// comparison shifts exactly this range.
		timeOp = &TimeOperation{Field: field.ref, Op: OpBetween, From: fmt.Sprint(from), To: fmt.Sprint(to)}
	case OpRelative:
		rangeName, ok := f.Value.(string)
		if !ok || !ValidRelative(RelativeDate(rangeName)) {
			return FilterNode{}, nil, planErr(CodeInvalidSpec, "unknown relative range %q", fmt.Sprint(f.Value))
		}
		from, to := resolveRelative(RelativeDate(rangeName), asOf.In(loc))
		node.Values = []any{from, to}
		node.TimeOp = RelativeDate(rangeName)
		timeOp = &TimeOperation{Field: field.ref, Op: OpRelative, Range: node.TimeOp, From: from, To: to, AsOf: asOf.In(loc).Format(time.RFC3339)}
	case OpIsNull, OpNotNull, OpIsTrue, OpIsFalse:
		node.Values = []any{}
	default:
		node.Values = []any{f.Value}
	}
	return node, timeOp, nil
}

// betweenBounds copies the two bounds of an explicit range.
func betweenBounds(value []any) []any {
	return append([]any{}, value...)
}

// widenDateOnly moves a date-only upper bound (YYYY-MM-DD) to the next day.
// Datetime bounds carry their intended instant and are returned unchanged.
func widenDateOnly(from, to any) (any, any, bool) {
	s, ok := to.(string)
	if !ok {
		return from, to, false
	}
	day, err := time.Parse("2006-01-02", s)
	if err != nil {
		return from, to, false
	}
	return from, day.AddDate(0, 0, 1).Format("2006-01-02"), true
}

// operatorFitsType rejects a filter whose operator or values cannot apply
// to the field's type, with a clear message instead of a database error.
func operatorFitsType(t semantic.FieldType, op FilterOp, value any) error {
	scalars := []any{}
	switch op {
	case OpIsNull, OpNotNull:
		return nil
	case OpIsTrue, OpIsFalse:
		if t != semantic.FieldBool {
			return planErr(CodeInvalidSpec, "operator %q applies only to boolean fields", op)
		}
		return nil
	case OpBefore, OpAfter, OpBetween, OpRelative:
		if t != semantic.FieldTime {
			return planErr(CodeInvalidSpec, "operator %q applies only to time dimensions", op)
		}
		return nil
	case OpContains, OpStartsWith:
		if t != semantic.FieldString {
			return planErr(CodeInvalidSpec, "operator %q applies only to text fields", op)
		}
		return nil
	case OpIn, OpNotIn:
		scalars = value.([]any)
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte:
		scalars = []any{value}
	}
	for _, v := range scalars {
		var want string
		switch v.(type) {
		case string:
			want = "text"
		case float64:
			want = "number"
		case bool:
			want = "boolean"
		}
		if !typeAccepts(t, want) {
			return planErr(CodeInvalidSpec, "filter value of type %s does not fit the %s field", want, t)
		}
	}
	return nil
}

func typeAccepts(t semantic.FieldType, valueKind string) bool {
	switch t {
	case semantic.FieldString:
		return valueKind == "text"
	case semantic.FieldNumber:
		return valueKind == "number"
	case semantic.FieldBool:
		return valueKind == "boolean"
	case semantic.FieldTime:
		return valueKind == "text"
	}
	return false
}

func leavesOf(m MeasureNode) []string {
	if m.Derived == nil {
		return []string{m.Field.Key()}
	}
	var out []string
	var walk func(*Expr)
	walk = func(e *Expr) {
		if e == nil {
			return
		}
		if e.Kind == ExprAgg && e.Agg != nil {
			out = append(out, e.Agg.Field.Key())
			return
		}
		walk(e.X)
		walk(e.Y)
	}
	walk(m.Derived)
	return out
}

func sortedIntersection(used map[string]bool, hidden map[string]bool) []string {
	var out []string
	for key := range used {
		if hidden[key] {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// ---- OptimizeLogicalPlan ----------------------------------------------------

// OptimizeLogicalPlan applies semantics-preserving rewrites: joins no node
// uses are pruned, duplicate sort keys and filters are dropped. It is
// idempotent: optimizing an optimized plan changes nothing.
func OptimizeLogicalPlan(plan *LogicalQueryPlan) error {
	used := map[string]bool{plan.BaseModel: true}
	for _, d := range plan.Dimensions {
		used[d.Field.Model] = true
	}
	for _, m := range plan.Measures {
		if m.Derived == nil {
			used[m.Field.Model] = true
			continue
		}
		for _, model := range modelsInExpr(m.Derived) {
			used[model] = true
		}
	}
	for _, f := range plan.Filters {
		used[f.Field.Model] = true
	}
	if plan.Security != nil {
		for _, f := range plan.Security.Predicates {
			used[f.Field.Model] = true
		}
	}
	// The hops must form a tree rooted at the base, each starting from a
	// model that is already joined. This is the last check before SQL.
	joined := map[string]bool{plan.BaseModel: true}
	for _, step := range plan.Joins {
		if !joined[step.FromModel] {
			return planErr(CodeNoJoinPath, "join to %q starts from %q, which is not joined yet", step.ToModel, step.FromModel)
		}
		if joined[step.ToModel] {
			return planErr(CodeJoinConflict, "%q is joined twice", step.ToModel)
		}
		joined[step.ToModel] = true
	}
	if len(plan.Dimensions)+len(plan.Measures) == 0 {
		return planErr(CodeInvalidSpec, "nothing to select")
	}

	// A hop is needed when its far model is used, or when a hop that
	// departs from its far model is needed — so need is propagated from the
	// outermost hop inward. Looking only one hop ahead dropped the middle of
	// every three-hop path.
	keep := make([]bool, len(plan.Joins))
	required := map[string]bool{}
	for i := len(plan.Joins) - 1; i >= 0; i-- {
		step := plan.Joins[i]
		if used[step.ToModel] || required[step.ToModel] {
			keep[i] = true
			required[step.FromModel] = true
		}
	}
	kept := make([]JoinStep, 0, len(plan.Joins))
	for i, step := range plan.Joins {
		if keep[i] {
			kept = append(kept, step)
			continue
		}
		plan.Diagnostics = append(plan.Diagnostics, diag("join_pruned", "info", "unused join to %q removed", step.ToModel))
	}
	plan.Joins = kept

	seenSort := map[string]bool{}
	sorts := plan.Sort[:0]
	for _, s := range plan.Sort {
		if !seenSort[s.Label] {
			seenSort[s.Label] = true
			sorts = append(sorts, s)
		}
	}
	plan.Sort = append([]SortNode{}, sorts...)

	seenFilter := map[string]bool{}
	filters := plan.Filters[:0]
	for _, f := range plan.Filters {
		key := f.Field.Key() + "|" + string(f.Op) + "|" + fmt.Sprint(f.Values)
		if !seenFilter[key] {
			seenFilter[key] = true
			filters = append(filters, f)
		}
	}
	plan.Filters = append([]FilterNode{}, filters...)
	plan.Complexity = plan.measureComplexity()
	return nil
}
