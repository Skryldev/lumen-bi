package querying

import (
	"errors"
	"fmt"
	"sort"
)

// ErrorCode is a stable, machine-readable reason for a planning failure.
// Clients branch on the code; the message is for humans.
type ErrorCode string

// Planning and compilation error codes.
const (
	// CodeInvalidSpec: the QuerySpec is malformed (shape, operator, grain…).
	CodeInvalidSpec ErrorCode = "INVALID_SPEC"
	// CodeUnknownModel: the base model does not exist in the semantic version.
	CodeUnknownModel ErrorCode = "UNKNOWN_MODEL"
	// CodeUnknownField: a measure, dimension, filter or sort field does not resolve.
	CodeUnknownField ErrorCode = "UNKNOWN_FIELD"
	// CodeInvalidExpression: a derived measure expression cannot be compiled.
	CodeInvalidExpression ErrorCode = "INVALID_EXPRESSION"
	// CodeForbidden: the principal may not run queries.
	CodeForbidden ErrorCode = "FORBIDDEN"
	// CodeMetricCycle: metrics reference each other in a cycle.
	CodeMetricCycle ErrorCode = "METRIC_CYCLE"
	// CodeNotPublished: the data source has no published semantic version.
	CodeNotPublished ErrorCode = "SEMANTIC_NOT_PUBLISHED"
	// CodeInvalidLayer: the published semantic layer itself is malformed.
	CodeInvalidLayer ErrorCode = "INVALID_SEMANTIC_LAYER"
	// CodeJoinDefinition: the semantic layer contains an unusable relationship.
	CodeJoinDefinition ErrorCode = "INVALID_JOIN_DEFINITION"
	// CodeAmbiguousJoin: several equally short join paths reach a model.
	CodeAmbiguousJoin ErrorCode = "AMBIGUOUS_JOIN_PATH"
	// CodeNoJoinPath: a referenced model is not connected to the base model.
	CodeNoJoinPath ErrorCode = "NO_JOIN_PATH"
	// CodeInvalidJoinHint: an explicit join path does not exist.
	CodeInvalidJoinHint ErrorCode = "INVALID_JOIN_PATH"
	// CodeJoinConflict: explicit paths for different models disagree.
	CodeJoinConflict ErrorCode = "JOIN_PATH_CONFLICT"
	// CodeFanOut: a one-to-many relationship would inflate an aggregate.
	CodeFanOut ErrorCode = "FAN_OUT_AGGREGATE"
	// CodeIncompatibleAgg: an aggregate is used where only a row value can be.
	CodeIncompatibleAgg ErrorCode = "INCOMPATIBLE_AGGREGATION"
	// CodeBudgetExceeded: the plan costs more than the configured budget.
	CodeBudgetExceeded ErrorCode = "BUDGET_EXCEEDED"
	// CodeRestrictedField: a policy hides a field from this principal.
	CodeRestrictedField ErrorCode = "RESTRICTED_FIELD"
	// CodePolicyBroken: a stored row policy that applies to the principal
	// cannot be applied (its field is gone, its value no longer fits). This
	// is a misconfiguration on the administrator's side, not a fault of the
	// request: the query is refused so that access is never widened.
	CodePolicyBroken ErrorCode = "POLICY_BROKEN"
)

// PlanError is a typed, user-facing planning failure. It maps to HTTP 400
// (FORBIDDEN and RESTRICTED_FIELD to 403, POLICY_BROKEN to 500) and carries
// structured details for diagnostics, such as the candidate join paths or
// the budget dimension that was exceeded.
type PlanError struct {
	Code    ErrorCode     `json:"code"`
	Message string        `json:"message"`
	Details []ErrorDetail `json:"details,omitempty"`
}

// ErrorDetail is one structured key/value fact about a PlanError. It is a
// slice, not a map, so serialization is deterministic.
type ErrorDetail struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func (e *PlanError) Error() string { return e.Message }

// detail builds the detail list from alternating key/value arguments.
func detail(kv ...any) []ErrorDetail {
	out := make([]ErrorDetail, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, ErrorDetail{Key: fmt.Sprint(kv[i]), Value: kv[i+1]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	if len(out) == 0 {
		return nil
	}
	return out
}

func planErr(code ErrorCode, format string, args ...any) *PlanError {
	return &PlanError{Code: code, Message: fmt.Sprintf(format, args...)}
}

func planErrDetail(code ErrorCode, format string, kv []any, args ...any) *PlanError {
	return &PlanError{Code: code, Message: fmt.Sprintf(format, args...), Details: detail(kv...)}
}

// NewPlanError builds a typed planning failure outside this package — a
// domain that validates what the planner will later apply (governance)
// reports its refusals in the same shape, so they reach the client with a
// stable code and structured details. kv is alternating key/value pairs.
func NewPlanError(code ErrorCode, message string, kv ...any) *PlanError {
	return &PlanError{Code: code, Message: message, Details: detail(kv...)}
}

// AsPlanCode returns the ErrorCode carried by err, if any.
func AsPlanCode(err error) (ErrorCode, bool) {
	var pe *PlanError
	if errors.As(err, &pe) {
		return pe.Code, true
	}
	return "", false
}

// IsPlanError reports whether err is a typed planning failure (HTTP 400).
func IsPlanError(err error) bool {
	_, ok := AsPlanCode(err)
	return ok
}
