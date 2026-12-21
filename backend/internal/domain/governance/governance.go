// Package governance is row- and column-level data security (ADR-0010):
// the admin-authored data-access policies of a data source, whom each one
// applies to, and their evaluation into the security context the query
// planner applies. Policies only ever narrow what a principal can see; they
// are resolved on the server for every query path and are never supplied
// by a client.
package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
)

// Kind of a policy.
type Kind string

// Policy kinds.
const (
	// KindRow is a predicate AND-ed into every query of the principals it
	// applies to, before aggregation.
	KindRow Kind = "row"
	// KindColumn lists fields the principals it applies to may not see.
	KindColumn Kind = "column"
)

// Caps on the shape of a policy.
const (
	maxNameRunes    = 120
	maxHiddenFields = 200
)

// rowOps are the operators a row policy may use (ADR-0010). Each one takes
// the same value shape it takes in a QuerySpec filter.
var rowOps = map[querying.FilterOp]bool{
	querying.OpEq: true, querying.OpNeq: true, querying.OpIn: true,
	querying.OpLt: true, querying.OpLte: true, querying.OpGt: true, querying.OpGte: true,
	querying.OpBetween: true,
}

// Policy is one admin-authored data-access rule of a data source.
type Policy struct {
	ID           string `json:"id"`
	DataSourceID string `json:"data_source_id"`
	Name         string `json:"name"`
	Kind         Kind   `json:"kind"`
	// Role the policy applies to: "editor" or "viewer"; "" = every
	// non-admin role.
	Role string `json:"role,omitempty"`
	// UserID of the one user the policy applies to; "" = everyone of the role.
	UserID string `json:"user_id,omitempty"`
	// Row rule: Field is the canonical key ("model.name") of a published
	// dimension; Value is the bound value — a scalar, a list for "in", or a
	// [from, to] pair for "between".
	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
	// Hidden lists the canonical keys of the fields a column policy hides.
	Hidden  []string `json:"hidden,omitempty"`
	Enabled bool     `json:"enabled"`

	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Patch changes a policy. A nil field leaves the value as it is.
type Patch struct {
	Name    *string
	Role    *string
	UserID  *string
	Field   *string
	Op      *string
	Value   *any
	Hidden  *[]string
	Enabled *bool
}

// Apply merges the patch into the policy.
func (p Policy) Apply(patch Patch) Policy {
	if patch.Name != nil {
		p.Name = *patch.Name
	}
	if patch.Role != nil {
		p.Role = *patch.Role
	}
	if patch.UserID != nil {
		p.UserID = *patch.UserID
	}
	if patch.Field != nil {
		p.Field = *patch.Field
	}
	if patch.Op != nil {
		p.Op = *patch.Op
	}
	if patch.Value != nil {
		p.Value = *patch.Value
	}
	if patch.Hidden != nil {
		p.Hidden = *patch.Hidden
	}
	if patch.Enabled != nil {
		p.Enabled = *patch.Enabled
	}
	return p
}

// Principal is who a query runs for.
type Principal struct {
	ID   string
	Role authz.Role
}

// AppliesTo reports whether the policy concerns the principal. Workspace
// administrators are never restricted: they author the policies and may
// change or remove any of them, so a policy over them would only be theatre.
func (p Policy) AppliesTo(principal Principal) bool {
	if !p.Enabled || principal.Role == authz.RoleAdmin {
		return false
	}
	if p.UserID != "" && p.UserID != principal.ID {
		return false
	}
	return p.Role == "" || p.Role == string(principal.Role)
}

// problem is a refusal in the planner's own error shape, so it reaches the
// client as a typed 400 with structured details.
func problem(message string, kv ...any) error {
	return querying.NewPlanError(querying.CodeInvalidSpec, message, kv...)
}

// CanonicalField reports whether key is a canonical field key — exactly
// "model.name", both parts valid identifiers.
func CanonicalField(key string) bool {
	model, name, found := strings.Cut(key, ".")
	return found && model != "" && name != "" && !strings.Contains(name, ".") &&
		querying.ValidFieldRef(model) && querying.ValidFieldRef(name)
}

// Normalize trims what can be trimmed, puts the hidden fields in a
// canonical order and makes numbers float64, so that equal policies compare
// equal and resolve to the same security context.
func (p Policy) Normalize() Policy {
	p.Name = strings.TrimSpace(p.Name)
	p.Field = strings.TrimSpace(p.Field)
	if len(p.Hidden) > 0 {
		seen := make(map[string]bool, len(p.Hidden))
		hidden := make([]string, 0, len(p.Hidden))
		for _, h := range p.Hidden {
			h = strings.TrimSpace(h)
			if h != "" && !seen[h] {
				seen[h] = true
				hidden = append(hidden, h)
			}
		}
		sort.Strings(hidden)
		if len(hidden) == 0 {
			hidden = nil
		}
		p.Hidden = hidden
	} else {
		p.Hidden = nil
	}
	p.Value = normalizeValue(p.Value)
	return p
}

// normalizeValue makes numbers float64 — the type the planner tests values
// against — whether they arrived as integers or were read back from storage.
func normalizeValue(v any) any {
	switch t := v.(type) {
	case nil, string, bool, float64:
		return v
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f
		}
		return v
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = normalizeValue(item)
		}
		return out
	}
	return v
}

// Validate checks a policy on its own: name, kind, whom it applies to and
// the shape of its rule. Whether the rule fits the published semantic layer
// is Check's job.
func (p Policy) Validate() error {
	if p.Name == "" {
		return problem("a policy needs a name", "name", p.Name)
	}
	if utf8.RuneCountInString(p.Name) > maxNameRunes {
		return problem(fmt.Sprintf("a policy name has at most %d characters", maxNameRunes), "name", p.Name)
	}
	switch authz.Role(p.Role) {
	case "", authz.RoleEditor, authz.RoleViewer:
	default:
		return problem(`role must be "editor" or "viewer": workspace administrators are not subject to policies`, "role", p.Role)
	}
	if p.UserID != "" && !querying.ValidUUID(p.UserID) {
		return problem("user_id must be a user's id", "user_id", p.UserID)
	}
	switch p.Kind {
	case KindRow:
		return p.validateRow()
	case KindColumn:
		return p.validateColumn()
	default:
		return problem(`kind must be "row" or "column"`, "kind", p.Kind)
	}
}

func (p Policy) validateRow() error {
	if !CanonicalField(p.Field) {
		return problem("a row policy names one field as model.name", "field", p.Field)
	}
	op := querying.FilterOp(p.Op)
	if !rowOps[op] {
		return problem(fmt.Sprintf("operator %q is not available for a row policy", p.Op), "op", p.Op)
	}
	// The value must have exactly the shape the planner accepts for a filter
	// with that operator — checked by the planner's own rule, not a second
	// definition of it.
	err := querying.ValidateQuerySpec(querying.Spec{
		Model:      "policy",
		Dimensions: []querying.DimensionSpec{{Name: "policy.field"}},
		Filters:    []querying.FilterSpec{{Field: p.Field, Op: op, Value: p.Value}},
	})
	if err == nil {
		return nil
	}
	var pe *querying.PlanError
	if !errors.As(err, &pe) {
		return err
	}
	return problem(strings.TrimPrefix(pe.Message, fmt.Sprintf("filter %q: ", p.Field)), "value", p.Value)
}

func (p Policy) validateColumn() error {
	if len(p.Hidden) == 0 {
		return problem("a column policy hides at least one field", "hidden", p.Hidden)
	}
	if len(p.Hidden) > maxHiddenFields {
		return problem(fmt.Sprintf("a column policy hides at most %d fields", maxHiddenFields), "hidden", len(p.Hidden))
	}
	for _, h := range p.Hidden {
		if !CanonicalField(h) {
			return problem("hidden fields are named as model.name", "hidden", h)
		}
	}
	return nil
}

// Fields indexes a published semantic layer by canonical field key.
type Fields struct {
	dimensions map[string]bool
	measures   map[string]bool
}

// IndexFields lists the dimensions and measures of a published layer.
func IndexFields(layer querying.SemanticLayer) Fields {
	names := make(map[string]string, len(layer.Models))
	for _, m := range layer.Models {
		names[m.ID] = m.Name
	}
	f := Fields{dimensions: map[string]bool{}, measures: map[string]bool{}}
	for _, d := range layer.Dimensions {
		if model, ok := names[d.ModelID]; ok {
			f.dimensions[model+"."+d.Name] = true
		}
	}
	for _, m := range layer.Measures {
		if model, ok := names[m.ModelID]; ok {
			f.measures[model+"."+m.Name] = true
		}
	}
	return f
}

// HasDimension reports whether key is a dimension of the layer.
func (f Fields) HasDimension(key string) bool { return f.dimensions[key] }

// Has reports whether key is a dimension or a measure of the layer.
func (f Fields) Has(key string) bool { return f.dimensions[key] || f.measures[key] }

// probePrincipal identifies the probe query a row policy is checked with.
const probePrincipal = "00000000-0000-4000-8000-000000000000"

// Check proves that the planner can apply a policy to a published layer:
// every field the policy names must exist there, and a row rule must plan.
// A row rule is checked by the planner itself — a probe query over the
// rule's model with the rule attached — so that what is saved is exactly
// what the planner will accept at query time. A nil error means the policy
// is applicable.
func Check(p Policy, layer querying.SemanticLayer, asOf time.Time, location *time.Location) error {
	fields := IndexFields(layer)
	switch p.Kind {
	case KindRow:
		if !fields.HasDimension(p.Field) {
			return problem(fmt.Sprintf("%q is not a dimension of the published semantic layer", p.Field), "field", p.Field)
		}
		model, _, _ := strings.Cut(p.Field, ".")
		probe := querying.PlanInput{
			Spec:      querying.Spec{Model: model, Dimensions: []querying.DimensionSpec{{Name: p.Field}}, Limit: 1},
			Principal: querying.Principal{ID: probePrincipal, Role: string(authz.RoleViewer)},
			Semantic:  layer, AsOf: asOf, Location: location,
			Security: &querying.SecurityContext{PolicyVersion: "probe", Rows: []querying.RowRule{{Field: p.Field, Op: querying.FilterOp(p.Op), Value: normalizeValue(p.Value)}}},
		}
		_, err := querying.Plan(probe)
		if err == nil {
			return nil
		}
		var pe *querying.PlanError
		if !errors.As(err, &pe) {
			return err
		}
		if pe.Code == querying.CodePolicyBroken {
			reason := reasonOf(pe)
			return problem(fmt.Sprintf("the rule cannot be applied to %q: %s", p.Field, reason), "field", p.Field, "op", p.Op, "reason", reason)
		}
		return err
	case KindColumn:
		for _, h := range p.Hidden {
			if !fields.Has(h) {
				return problem(fmt.Sprintf("%q is not a field of the published semantic layer", h), "hidden", h)
			}
		}
	}
	return nil
}

func reasonOf(pe *querying.PlanError) string {
	for _, d := range pe.Details {
		if d.Key == "reason" {
			if s, ok := d.Value.(string); ok {
				return s
			}
		}
	}
	return pe.Message
}

// Resolve evaluates the policies of one data source into the security
// context the planner applies for a principal. Every applicable row rule is
// AND-ed — a policy can only narrow a result — and the hidden fields are
// the union. Policies are read in a fixed order (by id), so the same policy
// set always yields the same context, the same plan and the same cache key.
// A principal no policy applies to gets nil: nothing about them is in a plan.
func Resolve(policies []Policy, principal Principal) *querying.SecurityContext {
	ordered := make([]Policy, 0, len(policies))
	for _, p := range policies {
		if p.AppliesTo(principal) {
			ordered = append(ordered, p)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	var rows []querying.RowRule
	var hidden []string
	seen := map[string]bool{}
	for _, p := range ordered {
		switch p.Kind {
		case KindRow:
			rows = append(rows, querying.RowRule{Field: p.Field, Op: querying.FilterOp(p.Op), Value: normalizeValue(p.Value)})
		case KindColumn:
			for _, h := range p.Hidden {
				if !seen[h] {
					seen[h] = true
					hidden = append(hidden, h)
				}
			}
		}
	}
	if len(rows) == 0 && len(hidden) == 0 {
		return nil
	}
	sort.Strings(hidden)
	return &querying.SecurityContext{PolicyVersion: version(rows, hidden), Rows: rows, Hidden: hidden}
}

// version fingerprints the effective rules. Two principals under the same
// rules share a version — and a cache entry — whoever authored the rules or
// under which names; any change to a rule changes the version, so a stale
// entry can never be served after a policy is edited, disabled or removed.
func version(rows []querying.RowRule, hidden []string) string {
	payload, err := json.Marshal(struct {
		Rows   []querying.RowRule `json:"rows"`
		Hidden []string           `json:"hidden"`
	}{rows, hidden})
	if err != nil {
		// Values come from JSON and are always marshalable. Should one not
		// be, share nothing rather than everything.
		return "v-unstable"
	}
	sum := sha256.Sum256(payload)
	return "v" + hex.EncodeToString(sum[:8])
}

// Status of a stored policy against the published layer.
const (
	// StatusOk: the policy applies to the current published layer.
	StatusOk = "ok"
	// StatusBroken: the layer changed under the policy — a field was removed
	// or retyped. Queries of the principals it applies to are refused until
	// an administrator fixes or disables it; they are never widened.
	StatusBroken = "broken"
	// StatusUnchecked: the data source has no published layer to check against.
	StatusUnchecked = "unchecked"
)

// Problem says why a policy cannot be applied to the published layer.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// View is a policy with what the published layer says about it.
type View struct {
	Policy
	Status  string   `json:"status"`
	Problem *Problem `json:"problem,omitempty"`
}

// Inspect checks each policy against the published layer — disabled ones
// too, so an administrator learns about a problem before re-enabling. A nil
// layer means nothing is published: every policy is then unchecked.
func Inspect(policies []Policy, layer *querying.SemanticLayer, asOf time.Time, location *time.Location) []View {
	out := make([]View, 0, len(policies))
	for _, p := range policies {
		v := View{Policy: p, Status: StatusOk}
		if layer == nil {
			v.Status = StatusUnchecked
		} else if err := Check(p, *layer, asOf, location); err != nil {
			v.Status = StatusBroken
			v.Problem = &Problem{Code: codeOf(err), Message: err.Error()}
		}
		out = append(out, v)
	}
	return out
}

func codeOf(err error) string {
	var pe *querying.PlanError
	if errors.As(err, &pe) {
		return string(pe.Code)
	}
	return "internal_error"
}

// Broken lists the enabled policies a layer leaves inapplicable: the ones
// whose principals are now refused and that a publish must report.
func Broken(views []View) []View {
	var out []View
	for _, v := range views {
		if v.Enabled && v.Status == StatusBroken {
			out = append(out, v)
		}
	}
	return out
}

// Effective is the resolution of a data source's policies for one
// principal: what every query of that principal on it will carry. It lets
// an administrator answer "what does this user see?" without being that user.
type Effective struct {
	UserID        string             `json:"user_id"`
	Role          string             `json:"role"`
	DataSourceID  string             `json:"data_source_id"`
	PolicyVersion string             `json:"policy_version,omitempty"`
	Rows          []querying.RowRule `json:"rows"`
	Hidden        []string           `json:"hidden"`
	Policies      []string           `json:"policies"`
}
