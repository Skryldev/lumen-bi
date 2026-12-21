package querying

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// PlanVersion is the format version of the serialized logical plan. It is
// part of the cache key, so a format change invalidates every cached entry.
const PlanVersion = 1

// LogicalQueryPlan is the complete, deterministic description of one query
// before SQL generation. It is a pure function of (normalized QuerySpec,
// semantic version, as-of time, principal's security context, budget). The
// SQL compiler renders exactly this and nothing else.
//
// Every slice is ordered and every struct has fixed field order, so the
// canonical JSON — and therefore the cache key — is stable.
type LogicalQueryPlan struct {
	PlanVersion     int                `json:"plan_version"`
	SemanticVersion int                `json:"semantic_version"`
	BaseModel       string             `json:"base_model"`
	Scan            ScanNode           `json:"scan"`
	Joins           []JoinStep         `json:"joins"`
	Dimensions      []DimensionNode    `json:"dimensions"`
	Measures        []MeasureNode      `json:"measures"`
	Filters         []FilterNode       `json:"filters"`
	TimeOps         []TimeOperation    `json:"time_operations,omitempty"`
	Comparison      *ComparisonPlan    `json:"comparison,omitempty"`
	Sort            []SortNode         `json:"sort"`
	Limit           int                `json:"limit"`
	Complexity      Complexity         `json:"complexity"`
	Security        *SecurityPredicate `json:"security,omitempty"`
	Restrictions    *ColumnRestriction `json:"restrictions,omitempty"`
	Diagnostics     []Diagnostic       `json:"diagnostics,omitempty"`
}

// ScanNode is the base table of the query.
type ScanNode struct {
	Model  string `json:"model"`
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table"`
}

// FieldRef is a resolved semantic field: its model, its name in the layer
// and the physical column it maps to.
type FieldRef struct {
	Model  string             `json:"model"`
	Name   string             `json:"name"`
	Column string             `json:"column"`
	Type   semantic.FieldType `json:"type"`
}

// Key is the qualified reference "model.name".
func (f FieldRef) Key() string { return f.Model + "." + f.Name }

// DimensionNode is one grouping output.
type DimensionNode struct {
	Field FieldRef `json:"field"`
	Grain string   `json:"grain,omitempty"` // empty = no time bucketing
	Label string   `json:"label"`           // output alias
}

// MeasureNode is one aggregated output. Exactly one of Agg or Derived is
// set.
type MeasureNode struct {
	Field    FieldRef `json:"field"`
	Agg      string   `json:"agg,omitempty"` // sum | avg | min | max | count | count_distinct
	Derived  *Expr    `json:"derived,omitempty"`
	Format   string   `json:"format,omitempty"`
	Decimals int      `json:"decimals,omitempty"`
	Label    string   `json:"label"`
}

// Expression node kinds.
const (
	ExprAgg = "agg" // leaf: an aggregate measure
	ExprNum = "num" // leaf: a numeric literal
	ExprNeg = "neg" // unary minus
	ExprAdd = "add"
	ExprSub = "sub"
	ExprMul = "mul"
	ExprDiv = "div" // division; the compiler guards the denominator
)

// Expr is a serializable arithmetic tree. Derived measures are fully
// expanded while planning, so every leaf is a plain aggregate.
type Expr struct {
	Kind   string       `json:"kind"`
	Agg    *MeasureNode `json:"agg,omitempty"`
	Number float64      `json:"number,omitempty"`
	X      *Expr        `json:"x,omitempty"`
	Y      *Expr        `json:"y,omitempty"`
}

// FilterNode is one row predicate. Values are the bound parameters, in
// binding order. A relative range is stored already resolved: Values holds
// [from, to] as ISO dates and TimeOp names the range.
type FilterNode struct {
	Field  FieldRef     `json:"field"`
	Op     FilterOp     `json:"op"`
	Values []any        `json:"values"`
	Source string       `json:"source,omitempty"` // "user" (default) or "policy"
	TimeOp RelativeDate `json:"time_op,omitempty"`
}

// TimeOperation records how a time range was resolved into the two bounds
// the compiled query uses: a relative range against the as-of time, or an
// explicit range whose date-only upper bound was widened to the next day.
type TimeOperation struct {
	Field FieldRef     `json:"field"`
	Op    FilterOp     `json:"op"`              // relative | between
	Range RelativeDate `json:"range,omitempty"` // the named range, for relative
	From  string       `json:"from"`
	To    string       `json:"to"`
	AsOf  string       `json:"as_of,omitempty"` // request time, for relative
}

// ComparisonPlan is the second execution a period comparison runs: the
// same plan over the shifted bounds of the query's own time range, merged
// into the answer as "<measure> previous" and "<measure> Δ%" columns. The
// bounds are in the key (the as-of is not), so the comparison is part of
// the plan's identity like everything else.
type ComparisonPlan struct {
	Type ComparisonType `json:"type"`
	// TimeOpIndex is the plan's time operation the shift applies to; there
	// is exactly one user time range in a compared query.
	TimeOpIndex int `json:"time_op_index"`
	// From/To are the shifted bounds, ISO with the workspace offset.
	From string `json:"from"`
	To   string `json:"to"`
}

// SortNode orders the result by one output label.
type SortNode struct {
	Label string `json:"label"`
	Desc  bool   `json:"desc"`
}

// Complexity is the measured cost of a plan along each budget dimension.
// Points is the weighted total an administrator can cap with one number.
type Complexity struct {
	Joins    int `json:"joins"`
	Filters  int `json:"filters"`
	GroupBys int `json:"group_bys"`
	Measures int `json:"measures"`
	Sorts    int `json:"sorts"`
	Points   int `json:"points"`
}

// SecurityPredicate holds the row-level policy predicates resolved for the
// principal. They are AND-ed into WHERE before aggregation and can never be
// supplied or weakened by the client. Filled by Phase 12 (governance).
type SecurityPredicate struct {
	PolicyVersion string       `json:"policy_version"`
	Predicates    []FilterNode `json:"predicates"`
}

// ColumnRestriction lists the fields hidden from the principal. Requesting
// one is a planning error. Filled by Phase 12 (governance).
type ColumnRestriction struct {
	PolicyVersion string   `json:"policy_version"`
	Hidden        []string `json:"hidden"` // field keys "model.name"
}

// CanonicalJSON is the stable serialization of the plan.
func (p *LogicalQueryPlan) CanonicalJSON() ([]byte, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// Hash is the canonical cache-key component for this plan: same plan, same
// hash, regardless of map iteration or input ordering.
//
// The as-of timestamp of a relative range is left out: two requests on the
// same day mean the same query. The bounds the range resolved to are in.
func (p *LogicalQueryPlan) Hash() (string, error) {
	c := *p
	c.TimeOps = append([]TimeOperation{}, p.TimeOps...)
	for i := range c.TimeOps {
		c.TimeOps[i].AsOf = ""
	}
	raw, err := c.CanonicalJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ComparisonQuery returns the sibling plan the comparison executes: this
// plan with the compared time range's bounds replaced and the comparison
// itself dropped. Nil when the plan has no comparison.
func (p *LogicalQueryPlan) ComparisonQuery() *LogicalQueryPlan {
	if p.Comparison == nil {
		return nil
	}
	op := p.TimeOps[p.Comparison.TimeOpIndex]
	c := p.Clone()
	c.Comparison = nil
	c.TimeOps[p.Comparison.TimeOpIndex].From, c.TimeOps[p.Comparison.TimeOpIndex].To, c.TimeOps[p.Comparison.TimeOpIndex].AsOf = p.Comparison.From, p.Comparison.To, ""
	for i := range c.Filters {
		f := &c.Filters[i]
		if f.Field == op.Field && f.Source == "user" && (f.Op == OpRelative || f.Op == OpBetween) {
			f.Values = []any{p.Comparison.From, p.Comparison.To}
			f.TimeOp = ""
		}
	}
	return c
}

// Clone returns an independent copy of the plan: the optimizer mutates plans,
// so a caller that keeps one must clone it first. Slices are copied; the
// expression trees and bound values are shared, and are never mutated.
func (p *LogicalQueryPlan) Clone() *LogicalQueryPlan {
	out := *p
	out.Joins = append([]JoinStep{}, p.Joins...)
	out.Dimensions = append([]DimensionNode{}, p.Dimensions...)
	out.Measures = append([]MeasureNode{}, p.Measures...)
	out.Filters = append([]FilterNode{}, p.Filters...)
	out.TimeOps = append([]TimeOperation{}, p.TimeOps...)
	if p.Comparison != nil {
		c := *p.Comparison
		out.Comparison = &c
	}
	out.Sort = append([]SortNode{}, p.Sort...)
	out.Diagnostics = append([]Diagnostic{}, p.Diagnostics...)
	if p.Security != nil {
		sec := *p.Security
		sec.Predicates = append([]FilterNode{}, p.Security.Predicates...)
		out.Security = &sec
	}
	if p.Restrictions != nil {
		r := *p.Restrictions
		r.Hidden = append([]string{}, p.Restrictions.Hidden...)
		out.Restrictions = &r
	}
	return &out
}

// OutputLabels lists the result column aliases in output order.
func (p *LogicalQueryPlan) OutputLabels() []string {
	out := make([]string, 0, len(p.Dimensions)+len(p.Measures))
	for _, d := range p.Dimensions {
		out = append(out, d.Label)
	}
	for _, m := range p.Measures {
		out = append(out, m.Label)
	}
	return out
}

// HasFanOutSensitiveAggregate reports whether any aggregate in the plan
// would be inflated by a one_to_many join. COUNT(DISTINCT …) is immune.
func (p *LogicalQueryPlan) HasFanOutSensitiveAggregate() (string, bool) {
	for _, m := range p.Measures {
		if leaf, ok := m.firstSensitiveLeaf(); ok {
			return m.Label + " (" + leaf + ")", true
		}
	}
	return "", false
}

func (m MeasureNode) firstSensitiveLeaf() (string, bool) {
	if m.Derived != nil {
		return m.Derived.firstSensitiveLeaf()
	}
	if m.Agg == string(semantic.AggCountDistinct) {
		return "", false
	}
	return m.Agg, true
}

func (e *Expr) firstSensitiveLeaf() (string, bool) {
	switch e.Kind {
	case ExprAgg:
		if e.Agg == nil {
			return "", false
		}
		return e.Agg.firstSensitiveLeaf()
	case ExprNum:
		return "", false
	default:
		if e.X != nil {
			if leaf, ok := e.X.firstSensitiveLeaf(); ok {
				return leaf, true
			}
		}
		if e.Y != nil {
			if leaf, ok := e.Y.firstSensitiveLeaf(); ok {
				return leaf, true
			}
		}
		return "", false
	}
}
