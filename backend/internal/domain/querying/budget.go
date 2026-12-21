package querying

// Budget bounds the cost of one query plan. A zero field is a real limit of
// zero (no joins, no sorts…). It is enforced before any SQL is generated or
// executed.
//
// Administrators can cap each dimension, and cap the weighted total
// (Points) with a single number.
type Budget struct {
	MaxJoins    int `json:"max_joins"`
	MaxFilters  int `json:"max_filters"`
	MaxGroupBys int `json:"max_group_bys"`
	MaxMeasures int `json:"max_measures"`
	MaxSorts    int `json:"max_sorts"`
	MaxRowLimit int `json:"max_row_limit"`
	MaxPoints   int `json:"max_points"`
}

// DefaultBudget matches the security-model defaults.
func DefaultBudget() Budget {
	return Budget{MaxJoins: 5, MaxFilters: 20, MaxGroupBys: 10, MaxMeasures: 20, MaxSorts: 5, MaxRowLimit: 10000, MaxPoints: 100}
}

// isZero reports whether no dimension of the budget is set.
func (b Budget) isZero() bool { return b == Budget{} }

// limits are, per dimension, the smallest and the largest value an
// administrator can configure. The maxima keep a typo from removing a limit
// altogether.
type budgetLimit struct {
	name string
	min  int
	max  int
}

// BudgetSettings lists the budget dimensions in a fixed order, as they are
// named in the API and in the workspace settings.
func BudgetSettings() []string {
	return []string{"max_joins", "max_filters", "max_group_bys", "max_measures", "max_sorts", "max_row_limit", "max_points"}
}

// budgetLimits lists every dimension in a fixed order, so the first invalid
// one is reported deterministically.
func budgetLimits() []budgetLimit {
	return []budgetLimit{
		{"max_joins", 0, 32},
		{"max_filters", 0, 1000},
		{"max_group_bys", 0, 100},
		{"max_measures", 0, 500},
		{"max_sorts", 0, 100},
		{"max_row_limit", 1, 1000000},
		{"max_points", 1, 10000},
	}
}

// Field returns the budget dimension by its setting name.
func (b *Budget) Field(name string) *int {
	switch name {
	case "max_joins":
		return &b.MaxJoins
	case "max_filters":
		return &b.MaxFilters
	case "max_group_bys":
		return &b.MaxGroupBys
	case "max_measures":
		return &b.MaxMeasures
	case "max_sorts":
		return &b.MaxSorts
	case "max_row_limit":
		return &b.MaxRowLimit
	default:
		return &b.MaxPoints
	}
}

// Validate checks that every dimension is within its configurable range.
func (b Budget) Validate() error {
	for _, l := range budgetLimits() {
		if v := *b.Field(l.name); v < l.min || v > l.max {
			return planErrDetail(CodeInvalidSpec, "query budget setting %q must be between %d and %d",
				[]any{"setting", l.name, "minimum", l.min, "maximum", l.max}, l.name, l.min, l.max)
		}
	}
	return nil
}

// BudgetOverrides is the configured part of a budget, as stored in the
// workspace settings. A nil field keeps the default; zero is a real limit.
type BudgetOverrides struct {
	MaxJoins    *int `json:"max_joins,omitempty"`
	MaxFilters  *int `json:"max_filters,omitempty"`
	MaxGroupBys *int `json:"max_group_bys,omitempty"`
	MaxMeasures *int `json:"max_measures,omitempty"`
	MaxSorts    *int `json:"max_sorts,omitempty"`
	MaxRowLimit *int `json:"max_row_limit,omitempty"`
	MaxPoints   *int `json:"max_points,omitempty"`
}

// Field returns the override by its setting name.
func (o *BudgetOverrides) Field(name string) **int {
	switch name {
	case "max_joins":
		return &o.MaxJoins
	case "max_filters":
		return &o.MaxFilters
	case "max_group_bys":
		return &o.MaxGroupBys
	case "max_measures":
		return &o.MaxMeasures
	case "max_sorts":
		return &o.MaxSorts
	case "max_row_limit":
		return &o.MaxRowLimit
	default:
		return &o.MaxPoints
	}
}

// Resolve lays the overrides over the default budget and validates the
// result, so a bad setting can never widen a limit by accident.
func (o BudgetOverrides) Resolve() (Budget, error) {
	b := DefaultBudget()
	for _, l := range budgetLimits() {
		if v := *o.Field(l.name); v != nil {
			*b.Field(l.name) = *v
		}
	}
	if err := b.Validate(); err != nil {
		return Budget{}, err
	}
	return b, nil
}

// Overrides is the difference between a budget and the default, for storage.
func (b Budget) Overrides() BudgetOverrides {
	d := DefaultBudget()
	var o BudgetOverrides
	for _, l := range budgetLimits() {
		if v := *b.Field(l.name); v != *d.Field(l.name) {
			value := v
			*o.Field(l.name) = &value
		}
	}
	return o
}

// Point weights. Joins dominate because each multiplies the rows the
// database must touch; COUNT(DISTINCT …) needs a sort or hash per group.
const (
	pointsJoin     = 3
	pointsFilter   = 1
	pointsGroupBy  = 2
	pointsMeasure  = 1
	pointsSort     = 1
	pointsDistinct = 2
)

// measureComplexity computes the cost of the plan.
func (p *LogicalQueryPlan) measureComplexity() Complexity {
	c := Complexity{
		Joins:    len(p.Joins),
		Filters:  len(p.Filters),
		GroupBys: len(p.Dimensions),
		Measures: len(p.Measures),
		Sorts:    len(p.Sort),
	}
	for _, m := range p.Measures {
		c.Points += pointsMeasure + pointsDistinct*m.distinctLeaves()
	}
	c.Points += pointsJoin*c.Joins + pointsFilter*c.Filters + pointsGroupBy*c.GroupBys + pointsSort*c.Sorts
	return c
}

func (m MeasureNode) distinctLeaves() int {
	if m.Derived != nil {
		return m.Derived.distinctLeaves()
	}
	if m.Agg == "count_distinct" {
		return 1
	}
	return 0
}

func (e *Expr) distinctLeaves() int {
	switch e.Kind {
	case ExprAgg:
		if e.Agg == nil {
			return 0
		}
		return e.Agg.distinctLeaves()
	case ExprNum:
		return 0
	default:
		n := 0
		if e.X != nil {
			n += e.X.distinctLeaves()
		}
		if e.Y != nil {
			n += e.Y.distinctLeaves()
		}
		return n
	}
}

// ValidateComplexityBudget is the pipeline's cost gate. It runs after the
// plan is built and before any SQL is generated. The error names the first
// dimension that is over budget, with the current value and the limit.
func ValidateComplexityBudget(p *LogicalQueryPlan, b Budget) error {
	if b.isZero() {
		b = DefaultBudget()
	}
	if err := b.Validate(); err != nil {
		return err
	}
	// A plan without a row limit gets the maximum; it is never unbounded.
	if p.Limit <= 0 {
		p.Limit = b.MaxRowLimit
	}
	p.Complexity = p.measureComplexity()
	c := p.Complexity
	for _, d := range []struct {
		which   string
		current int
		limit   int
	}{
		{"joins", c.Joins, b.MaxJoins},
		{"filters", c.Filters, b.MaxFilters},
		{"group_bys", c.GroupBys, b.MaxGroupBys},
		{"measures", c.Measures, b.MaxMeasures},
		{"sorts", c.Sorts, b.MaxSorts},
		{"points", c.Points, b.MaxPoints},
	} {
		if d.current > d.limit {
			return planErrDetail(CodeBudgetExceeded, "query exceeds the %s budget: %d used, %d allowed",
				[]any{"which", d.which, "current", d.current, "limit", d.limit}, d.which, d.current, d.limit)
		}
	}
	if p.Limit > b.MaxRowLimit {
		return planErrDetail(CodeBudgetExceeded, "limit exceeds the maximum of %d rows", []any{"which", "row_limit", "current", p.Limit, "limit", b.MaxRowLimit}, b.MaxRowLimit)
	}
	return nil
}
