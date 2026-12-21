// Package querying holds the QuerySpec contract, validation and the SQL
// compiler. Users never write SQL (spec §5.1): every query is a structured
// spec validated against the published semantic layer and compiled into
// fully parameterized SQL.
package querying

// SortDir is a sort direction.
type SortDir string

// Supported sort directions.
const (
	SortAsc  SortDir = "asc"
	SortDesc SortDir = "desc"
)

// FilterOp is a predicate operator (availability depends on field type).
type FilterOp string

// Supported operators.
const (
	OpEq         FilterOp = "eq"
	OpNeq        FilterOp = "neq"
	OpIn         FilterOp = "in"
	OpNotIn      FilterOp = "not_in"
	OpContains   FilterOp = "contains"
	OpStartsWith FilterOp = "starts_with"
	OpIsNull     FilterOp = "is_null"
	OpNotNull    FilterOp = "not_null"
	OpGt         FilterOp = "gt"
	OpGte        FilterOp = "gte"
	OpLt         FilterOp = "lt"
	OpLte        FilterOp = "lte"
	OpBetween    FilterOp = "between"
	OpBefore     FilterOp = "before"
	OpAfter      FilterOp = "after"
	OpRelative   FilterOp = "relative"
	OpIsTrue     FilterOp = "is_true"
	OpIsFalse    FilterOp = "is_false"
)

// RelativeDate names a relative time range resolved to absolute ISO bounds at compile time.
type RelativeDate string

// Relative date ranges for time filters.
const (
	RelToday       RelativeDate = "today"
	RelYesterday   RelativeDate = "yesterday"
	RelLast7Days   RelativeDate = "last_7_days"
	RelLast30Days  RelativeDate = "last_30_days"
	RelThisWeek    RelativeDate = "this_week"
	RelThisMonth   RelativeDate = "this_month"
	RelThisQuarter RelativeDate = "this_quarter"
	RelLastQuarter RelativeDate = "last_quarter"
	RelThisYear    RelativeDate = "this_year"
)

// ValidRelative reports whether the range is supported.
func ValidRelative(r RelativeDate) bool {
	switch r {
	case RelToday, RelYesterday, RelLast7Days, RelLast30Days, RelThisWeek,
		RelThisMonth, RelThisQuarter, RelLastQuarter, RelThisYear:
		return true
	}
	return false
}

// DimensionSpec is one grouping field with an optional time grain.
type DimensionSpec struct {
	Name  string `json:"name"`
	Grain string `json:"grain,omitempty"` // hour|day|week|month|quarter|year (time dims only)
}

// FilterSpec is one predicate.
type FilterSpec struct {
	Field string   `json:"field"`
	Op    FilterOp `json:"op"`
	Value any      `json:"value,omitempty"` // scalar, array, or {relative: "..."} / [from, to]
}

// SortSpec is one ordering clause.
type SortSpec struct {
	Field string  `json:"field"`
	Dir   SortDir `json:"dir"`
}

// JoinPathHint is an explicit join path to one model, used to settle an
// ambiguity (ADR-0016). Via lists model names starting right after the
// base model. When several relationships join the same two models, an
// entry may pin one as "model#relationshipId".
type JoinPathHint struct {
	To  string   `json:"to"`
	Via []string `json:"via"`
}

// ComparisonType names the period a query is compared against.
type ComparisonType string

// Period comparisons (SEM-13).
const (
	// ComparePreviousPeriod: the same length immediately before the range.
	ComparePreviousPeriod ComparisonType = "previous_period"
	// ComparePreviousMonth: the range shifted back one calendar month (MoM).
	ComparePreviousMonth ComparisonType = "previous_month"
	// ComparePreviousQuarter: shifted back one calendar quarter (QoQ).
	ComparePreviousQuarter ComparisonType = "previous_quarter"
	// ComparePreviousYear: shifted back one calendar year (YoY).
	ComparePreviousYear ComparisonType = "previous_year"
)

// ValidComparison reports whether the type is supported.
func ValidComparison(c ComparisonType) bool {
	switch c {
	case ComparePreviousPeriod, ComparePreviousMonth, ComparePreviousQuarter, ComparePreviousYear:
		return true
	}
	return false
}

// Comparison asks for a second result over a shifted period, merged into
// the answer as "<measure> previous" and "<measure> Δ%" columns. It shifts
// the query's own time range — the one relative or explicit range on a
// time dimension — and never widens it.
type Comparison struct {
	Type ComparisonType `json:"type"`
}

// Spec is the complete query contract (spec §6.2).
type Spec struct {
	Model      string          `json:"model"`
	Measures   []string        `json:"measures"`
	Dimensions []DimensionSpec `json:"dimensions"`
	Filters    []FilterSpec    `json:"filters"`
	Sort       []SortSpec      `json:"sort"`
	Limit      int             `json:"limit"`
	JoinPaths  []JoinPathHint  `json:"join_paths,omitempty"`
	Compare    *Comparison     `json:"compare,omitempty"`
}
