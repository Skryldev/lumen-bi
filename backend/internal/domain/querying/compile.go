package querying

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// CompiledQuery is parameterized SQL plus its bound values, in order.
type CompiledQuery struct {
	SQL    string
	Params []any
}

// Compile renders a logical plan as PostgreSQL SQL. It is a pure function of
// the plan: the same plan always yields byte-identical SQL and parameters.
//
// Nothing is resolved against a semantic layer here. Every identifier comes
// from the plan and is re-validated as defense in depth; every value is a
// bound parameter and never enters the SQL text.
func Compile(plan *LogicalQueryPlan) (CompiledQuery, error) {
	if err := validateForCompile(plan); err != nil {
		return CompiledQuery{}, err
	}
	q := CompiledQuery{Params: []any{}}
	baseRef, err := quotedQualified(plan.Scan.Schema, plan.Scan.Table)
	if err != nil {
		return CompiledQuery{}, err
	}
	// aliases maps a model to the SQL reference of its table: the base
	// model is its (quoted) table, every joined model is its alias.
	aliases := map[string]string{plan.BaseModel: baseRef}
	from := baseRef
	for _, step := range plan.Joins {
		far, err := quoteIdent(step.ToModel)
		if err != nil {
			return CompiledQuery{}, err
		}
		near := baseRef
		if step.FromModel != plan.BaseModel {
			if near, err = quoteIdent(step.FromModel); err != nil {
				return CompiledQuery{}, err
			}
		}
		target, err := quotedQualified(step.ToSchema, step.ToTable)
		if err != nil {
			return CompiledQuery{}, err
		}
		// The relationship's columns stay attached to their own models no
		// matter which way it is traversed.
		nearColumn, farColumn := step.Edge.FromColumn, step.Edge.ToColumn
		if !step.Forward {
			nearColumn, farColumn = step.Edge.ToColumn, step.Edge.FromColumn
		}
		nearCol, err := quoteIdent(nearColumn)
		if err != nil {
			return CompiledQuery{}, err
		}
		farCol, err := quoteIdent(farColumn)
		if err != nil {
			return CompiledQuery{}, err
		}
		joinType := strings.ToUpper(step.Edge.Type)
		if joinType != "INNER" && joinType != "LEFT" {
			joinType = "LEFT"
		}
		// ON <near>.<near column> = <far>.<far column>: the hop joins the
		// far model to the model it was reached from, which for a multi-hop
		// path is the previous hop, not the base table.
		from += fmt.Sprintf(" %s JOIN %s AS %s ON %s.%s = %s.%s", joinType, target, far, near, nearCol, far, farCol)
		aliases[step.ToModel] = far
	}

	selects := make([]string, 0, len(plan.Dimensions)+len(plan.Measures))
	groupBy := make([]string, 0, len(plan.Dimensions))
	for _, d := range plan.Dimensions {
		expr, err := dimensionSQL(aliases, d)
		if err != nil {
			return CompiledQuery{}, err
		}
		selects = append(selects, expr+" AS "+quoteLabel(d.Label))
		groupBy = append(groupBy, expr)
	}
	for _, m := range plan.Measures {
		expr, err := measureSQL(aliases, m)
		if err != nil {
			return CompiledQuery{}, err
		}
		selects = append(selects, expr+" AS "+quoteLabel(m.Label))
	}
	if len(selects) == 0 {
		return CompiledQuery{}, planErr(CodeInvalidSpec, "nothing to select")
	}

	wheres := make([]string, 0, len(plan.Filters))
	for _, f := range plan.Filters {
		clause, err := filterSQL(aliases, f, &q)
		if err != nil {
			return CompiledQuery{}, err
		}
		wheres = append(wheres, clause)
	}
	if plan.Security != nil {
		for _, f := range plan.Security.Predicates {
			clause, err := filterSQL(aliases, f, &q)
			if err != nil {
				return CompiledQuery{}, err
			}
			wheres = append(wheres, clause)
		}
	}

	sql := "SELECT " + strings.Join(selects, ", ") + " FROM " + from
	if len(wheres) > 0 {
		sql += " WHERE " + strings.Join(wheres, " AND ")
	}
	if len(groupBy) > 0 {
		sql += " GROUP BY " + strings.Join(groupBy, ", ")
	}
	for _, s := range plan.Sort {
		dir := "ASC"
		if s.Desc {
			dir = "DESC"
		}
		sql += " ORDER BY " + quoteLabel(s.Label) + " " + dir
	}
	sql += " LIMIT " + strconv.Itoa(plan.Limit)
	q.SQL = sql
	return q, nil
}

// validateForCompile re-checks the plan's invariants. The planner already
// guarantees them; this is the last line of defense before SQL text exists.
func validateForCompile(plan *LogicalQueryPlan) error {
	if plan == nil {
		return planErr(CodeInvalidSpec, "no plan")
	}
	if plan.BaseModel == "" || plan.Scan.Table == "" {
		return planErr(CodeInvalidSpec, "plan has no base table")
	}
	if plan.PlanVersion != PlanVersion {
		return planErr(CodeInvalidSpec, "unsupported plan version %d", plan.PlanVersion)
	}
	for _, ident := range []string{plan.BaseModel, plan.Scan.Schema, plan.Scan.Table} {
		if ident == "" {
			continue
		}
		if _, err := quoteIdent(ident); err != nil {
			return err
		}
	}
	joined := map[string]bool{plan.BaseModel: true}
	for _, step := range plan.Joins {
		// Steps are ordered from the base outwards: every hop must start
		// from a model that is already in the FROM clause.
		if !joined[step.FromModel] {
			return planErr(CodeNoJoinPath, "join to %q starts from %q, which is not joined yet", step.ToModel, step.FromModel)
		}
		for _, ident := range []string{step.ToModel, step.Edge.FromColumn, step.Edge.ToColumn, step.ToTable} {
			if _, err := quoteIdent(ident); err != nil {
				return err
			}
		}
		if step.ToSchema != "" {
			if _, err := quoteIdent(step.ToSchema); err != nil {
				return err
			}
		}
		if joined[step.ToModel] {
			return planErr(CodeJoinConflict, "%q is joined twice", step.ToModel)
		}
		joined[step.ToModel] = true
	}
	columnOf := func(f FieldRef) error {
		if !joined[f.Model] {
			return planErr(CodeNoJoinPath, "model %q is not joined", f.Model)
		}
		if f.Column == "" {
			return nil
		}
		_, err := quoteIdent(f.Column)
		return err
	}
	labels := map[string]bool{}
	claim := func(label string) error {
		if labels[label] {
			return planErr(CodeInvalidSpec, "output %q is selected twice", label)
		}
		labels[label] = true
		return nil
	}
	for _, d := range plan.Dimensions {
		if err := columnOf(d.Field); err != nil {
			return err
		}
		if err := claim(d.Label); err != nil {
			return err
		}
		if d.Grain != "" && (!semantic.ValidGrain(semantic.TimeGrain(d.Grain)) || d.Field.Type != semantic.FieldTime) {
			return planErr(CodeInvalidSpec, "invalid grain %q", d.Grain)
		}
	}
	for _, m := range plan.Measures {
		if err := claim(m.Label); err != nil {
			return err
		}
		if m.Derived == nil {
			if m.Agg == "" {
				return planErr(CodeInvalidExpression, "measure %q has neither an aggregate nor an expression", m.Label)
			}
			if err := columnOf(m.Field); err != nil {
				return err
			}
			continue
		}
		var walk func(*Expr) error
		walk = func(e *Expr) error {
			if e == nil {
				return planErr(CodeInvalidExpression, "measure %q has an incomplete expression", m.Label)
			}
			switch e.Kind {
			case ExprAgg:
				if e.Agg == nil || e.Agg.Agg == "" {
					return planErr(CodeInvalidExpression, "measure %q references a leaf without an aggregate", m.Label)
				}
				return columnOf(e.Agg.Field)
			case ExprNum:
				return nil
			case ExprNeg:
				return walk(e.X)
			case ExprAdd, ExprSub, ExprMul, ExprDiv:
				if err := walk(e.X); err != nil {
					return err
				}
				return walk(e.Y)
			default:
				return planErr(CodeInvalidExpression, "measure %q has an unknown expression node", m.Label)
			}
		}
		if err := walk(m.Derived); err != nil {
			return err
		}
	}
	for _, s := range plan.Sort {
		if !labels[s.Label] {
			return planErr(CodeInvalidSpec, "sort key %q is not an output", s.Label)
		}
	}
	if plan.Limit <= 0 {
		return planErr(CodeInvalidSpec, "plan has no row limit")
	}
	return nil
}

// outputLabel is the AS alias of an output.
func outputLabel(model, name, grain string) string {
	if grain != "" {
		return model + "." + name + "@" + grain
	}
	return model + "." + name
}

func tableRef(aliases map[string]string, model string) (string, error) {
	ref, ok := aliases[model]
	if !ok {
		return "", planErr(CodeNoJoinPath, "model %q is not joined", model)
	}
	return ref, nil
}

// dimensionSQL renders a dimension, bucketed with date_trunc for a grain.
func dimensionSQL(aliases map[string]string, d DimensionNode) (string, error) {
	table, err := tableRef(aliases, d.Field.Model)
	if err != nil {
		return "", err
	}
	col, err := quoteIdent(d.Field.Column)
	if err != nil {
		return "", err
	}
	ref := table + "." + col
	if d.Grain == "" {
		return ref, nil
	}
	if d.Field.Type != semantic.FieldTime {
		return "", planErr(CodeInvalidSpec, "grain on non-time field %q", d.Field.Name)
	}
	if !semantic.ValidGrain(semantic.TimeGrain(d.Grain)) {
		return "", planErr(CodeInvalidSpec, "invalid grain %q", d.Grain)
	}
	// Weeks start on Monday (ISO) — product decision.
	return fmt.Sprintf(`date_trunc('%s', %s)`, d.Grain, ref), nil
}

func measureSQL(aliases map[string]string, m MeasureNode) (string, error) {
	if m.Derived != nil {
		return exprSQL(aliases, m.Derived)
	}
	return aggregateSQL(aliases, m)
}

func aggregateSQL(aliases map[string]string, m MeasureNode) (string, error) {
	table, err := tableRef(aliases, m.Field.Model)
	if err != nil {
		return "", err
	}
	if m.Agg == string(semantic.AggCount) && m.Field.Column == "" {
		return "COUNT(*)", nil
	}
	col, err := quoteIdent(m.Field.Column)
	if err != nil {
		return "", err
	}
	ref := table + "." + col
	switch semantic.Aggregation(m.Agg) {
	case semantic.AggSum:
		return "SUM(" + ref + ")", nil
	case semantic.AggAvg:
		return "AVG(" + ref + ")", nil
	case semantic.AggMin:
		return "MIN(" + ref + ")", nil
	case semantic.AggMax:
		return "MAX(" + ref + ")", nil
	case semantic.AggCount:
		return "COUNT(" + ref + ")", nil
	case semantic.AggCountDistinct:
		return "COUNT(DISTINCT " + ref + ")", nil
	default:
		return "", planErr(CodeInvalidExpression, "measure %q has no aggregation", m.Label)
	}
}

// exprSQL renders a derived-measure expression. Division guards the
// denominator with NULLIF so it yields NULL instead of failing.
func exprSQL(aliases map[string]string, e *Expr) (string, error) {
	switch e.Kind {
	case ExprAgg:
		if e.Agg == nil {
			return "", planErr(CodeInvalidExpression, "incomplete expression")
		}
		return aggregateSQL(aliases, *e.Agg)
	case ExprNum:
		return strconv.FormatFloat(e.Number, 'f', -1, 64), nil
	case ExprNeg:
		x, err := exprSQL(aliases, e.X)
		if err != nil {
			return "", err
		}
		return "(- " + x + ")", nil
	}
	x, err := exprSQL(aliases, e.X)
	if err != nil {
		return "", err
	}
	y, err := exprSQL(aliases, e.Y)
	if err != nil {
		return "", err
	}
	if e.Kind == ExprDiv {
		// A literal denominator needs the guard only when it is zero.
		if e.Y != nil && e.Y.Kind == ExprNum && e.Y.Number != 0 {
			return "(" + x + " / " + y + ")", nil
		}
		return "(" + x + " / NULLIF(" + y + ", 0))", nil
	}
	var op string
	switch e.Kind {
	case ExprAdd:
		op = "+"
	case ExprSub:
		op = "-"
	case ExprMul:
		op = "*"
	default:
		return "", planErr(CodeInvalidExpression, "unknown operator %q", e.Kind)
	}
	return "(" + x + " " + op + " " + y + ")", nil
}

// filterSQL renders one row predicate and appends its bound parameters.
func filterSQL(aliases map[string]string, f FilterNode, q *CompiledQuery) (string, error) {
	table, err := tableRef(aliases, f.Field.Model)
	if err != nil {
		return "", err
	}
	col, err := quoteIdent(f.Field.Column)
	if err != nil {
		return "", err
	}
	ref := table + "." + col
	bind := func(v any) string {
		q.Params = append(q.Params, v)
		return "$" + strconv.Itoa(len(q.Params))
	}
	switch f.Op {
	case OpEq, OpNeq:
		if len(f.Values) != 1 {
			return "", planErr(CodeInvalidSpec, "filter on %q needs exactly one value", f.Field.Name)
		}
		op := "="
		if f.Op == OpNeq {
			op = "<>"
		}
		return ref + " " + op + " " + bind(f.Values[0]), nil
	case OpIn, OpNotIn:
		if len(f.Values) == 0 {
			return "", planErr(CodeInvalidSpec, "filter on %q needs a non-empty list", f.Field.Name)
		}
		placeholders := make([]string, 0, len(f.Values))
		for _, v := range f.Values {
			placeholders = append(placeholders, bind(v))
		}
		op := "IN"
		if f.Op == OpNotIn {
			op = "NOT IN"
		}
		return ref + " " + op + " (" + strings.Join(placeholders, ", ") + ")", nil
	case OpContains, OpStartsWith:
		if len(f.Values) != 1 {
			return "", planErr(CodeInvalidSpec, "filter on %q needs exactly one value", f.Field.Name)
		}
		if f.Op == OpContains {
			return ref + " ILIKE '%' || " + bind(f.Values[0]) + " || '%'", nil
		}
		return ref + " ILIKE " + bind(f.Values[0]) + " || '%'", nil
	case OpIsNull:
		return ref + " IS NULL", nil
	case OpNotNull:
		return ref + " IS NOT NULL", nil
	case OpIsTrue:
		return ref + " IS TRUE", nil
	case OpIsFalse:
		return ref + " IS NOT TRUE", nil
	case OpGt, OpGte, OpLt, OpLte:
		if len(f.Values) != 1 {
			return "", planErr(CodeInvalidSpec, "filter on %q needs exactly one value", f.Field.Name)
		}
		ops := map[FilterOp]string{OpGt: ">", OpGte: ">=", OpLt: "<", OpLte: "<="}
		return ref + " " + ops[f.Op] + " " + bind(f.Values[0]), nil
	case OpBefore, OpAfter:
		if len(f.Values) != 1 {
			return "", planErr(CodeInvalidSpec, "time filter on %q needs exactly one value", f.Field.Name)
		}
		op := "<"
		if f.Op == OpAfter {
			op = ">"
		}
		return ref + " " + op + " " + bind(f.Values[0]), nil
	case OpBetween, OpRelative:
		if len(f.Values) != 2 {
			return "", planErr(CodeInvalidSpec, "range filter on %q needs two bounds", f.Field.Name)
		}
		// Both ranges are half-open [from, to): a row stamped exactly at
		// the upper bound belongs to the next period.
		return fmt.Sprintf("%s >= %s AND %s < %s", ref, bind(f.Values[0]), ref, bind(f.Values[1])), nil
	default:
		return "", planErr(CodeInvalidSpec, "unsupported operator %q", f.Op)
	}
}

// quoteIdent whitelists an identifier through strict character validation
// before double-quoting (spec §5.2: identifier whitelisting). The check
// comes first, so the escaping can never be reached with a quote.
func quoteIdent(ident string) (string, error) {
	if ident == "" {
		return "", planErr(CodeInvalidSpec, "empty identifier")
	}
	for _, r := range ident {
		isIdentChar := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isIdentChar {
			return "", planErr(CodeInvalidSpec, "invalid character in identifier %q", ident)
		}
	}
	return `"` + ident + `"`, nil
}

// quoteLabel quotes a SELECT output alias. Labels are built from validated
// model and field names plus the separators '.' and '@'.
func quoteLabel(label string) string {
	return `"` + strings.ReplaceAll(label, `"`, `""`) + `"`
}

// quotedQualified renders "schema"."table", or "table" for the public
// schema (the unqualified form keeps SQL short and matches pg defaults).
func quotedQualified(schema, table string) (string, error) {
	t, err := quoteIdent(table)
	if err != nil {
		return "", err
	}
	if schema == "" || strings.EqualFold(schema, "public") {
		return t, nil
	}
	s, err := quoteIdent(schema)
	if err != nil {
		return "", err
	}
	return s + "." + t, nil
}

// resolveRelative converts a relative range into half-open bounds
// [from, to). "Today" is decided by the wall clock of now's location, and
// the bounds carry that offset (RFC 3339), so the result does not depend on
// the database session's timezone. Calendar arithmetic uses AddDate, so a
// daylight-saving change cannot shift a day by an hour.
func resolveRelative(r RelativeDate, now time.Time) (string, string) {
	year, month, day := now.Date()
	loc := now.Location()
	start := time.Date(year, month, day, 0, 0, 0, 0, loc)
	days := func(n int) time.Time { return start.AddDate(0, 0, n) }
	iso := func(t time.Time) string { return t.Format(time.RFC3339) }
	firstOfQuarter := time.Date(year, time.Month(((int(month)-1)/3)*3+1), 1, 0, 0, 0, 0, loc)
	switch r {
	case RelToday:
		return iso(start), iso(days(1))
	case RelYesterday:
		return iso(days(-1)), iso(start)
	case RelLast7Days:
		return iso(days(-6)), iso(days(1))
	case RelLast30Days:
		return iso(days(-29)), iso(days(1))
	case RelThisWeek:
		offset := int(now.Weekday()) // Sunday = 0
		if offset == 0 {
			offset = 7
		}
		weekStart := days(-(offset - 1))
		return iso(weekStart), iso(weekStart.AddDate(0, 0, 7))
	case RelThisMonth:
		monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc)
		return iso(monthStart), iso(monthStart.AddDate(0, 1, 0))
	case RelThisQuarter:
		return iso(firstOfQuarter), iso(firstOfQuarter.AddDate(0, 3, 0))
	case RelLastQuarter:
		return iso(firstOfQuarter.AddDate(0, -3, 0)), iso(firstOfQuarter)
	case RelThisYear:
		yearStart := time.Date(year, 1, 1, 0, 0, 0, 0, loc)
		return iso(yearStart), iso(yearStart.AddDate(1, 0, 0))
	// Period-to-date: from the start of the period through the whole of
	// today — never the period's future dates.
	case RelMonthToDate:
		monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc)
		return iso(monthStart), iso(days(1))
	case RelQuarterToDate:
		return iso(firstOfQuarter), iso(days(1))
	case RelYearToDate:
		yearStart := time.Date(year, 1, 1, 0, 0, 0, 0, loc)
		return iso(yearStart), iso(days(1))
	}
	// Rolling windows arrive canonicalized ("last_n_days:14"). Days walk
	// back day-aligned; months align to month starts so a comparison shift
	// lands on whole months.
	if kind, n, ok := rollingLength(r); ok {
		switch RelativeDate(kind) {
		case RelLastNDays:
			return iso(days(-(n - 1))), iso(days(1))
		case RelLastNMonths:
			monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc)
			return iso(monthStart.AddDate(0, -(n - 1), 0)), iso(days(1))
		}
	}
	return iso(start), iso(days(1))
}
