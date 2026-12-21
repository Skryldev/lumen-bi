// Package settings models the workspace settings an administrator can
// change at runtime: the query complexity budget and the workspace time
// zone. Resolution is layered — default, then environment, then the stored
// value — and every effective value knows where it came from. Pure domain.
package settings

import (
	"fmt"
	"time"

	"github.com/lumenbi/backend/internal/domain/querying"
)

// Setting keys, as stored (one row each).
const (
	// KeyTimezone holds the IANA name of the workspace time zone.
	KeyTimezone = "workspace.timezone"
	// KeyBudget holds the configured part of the query budget.
	KeyBudget = "query.budget"
)

// DefaultTimezone is used when nothing configures a zone.
const DefaultTimezone = "UTC"

// Source is where an effective value came from.
type Source string

// Sources, in ascending precedence.
const (
	SourceDefault  Source = "default"
	SourceEnv      Source = "env"
	SourceDatabase Source = "database"
)

// Workspace is the configurable part of the workspace. A zero value means
// "nothing is configured": an empty zone and nil budget fields fall through
// to the next layer.
type Workspace struct {
	Timezone string                   `json:"timezone,omitempty"`
	Budget   querying.BudgetOverrides `json:"budget,omitempty"`
}

// Effective is the resolved configuration the query engine consumes.
type Effective struct {
	Timezone string
	Location *time.Location
	Budget   querying.Budget
	// Sources records, per setting name, where the effective value came
	// from: "timezone" and the budget setting names.
	Sources map[string]Source
}

// Setting is one effective value, as listed by the admin API.
type Setting struct {
	Name   string `json:"name"`
	Value  any    `json:"value"`
	Source Source `json:"source"`
}

// List is the admin-facing view of every effective setting.
type List struct {
	Settings []Setting `json:"settings"`
}

// Validate checks a workspace configuration on its own: the zone must be a
// real IANA name and the budget must resolve.
func (w Workspace) Validate() error {
	if w.Timezone != "" {
		if _, err := LoadZone(w.Timezone); err != nil {
			return err
		}
	}
	if _, err := w.Budget.Resolve(); err != nil {
		return err
	}
	return nil
}

// LoadZone loads an IANA zone by name. "Local" is refused: it would depend
// on the server's environment rather than on a configured value.
func LoadZone(name string) (*time.Location, error) {
	if name == "Local" || name == "" {
		return nil, fmt.Errorf("unknown time zone %q", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q", name)
	}
	return loc, nil
}

// Resolve lays the stored configuration over the environment's over the
// defaults, field by field.
func Resolve(env, stored Workspace) (Effective, error) {
	out := Effective{Timezone: DefaultTimezone, Sources: map[string]Source{}}
	utc, err := LoadZone(DefaultTimezone)
	if err != nil {
		return Effective{}, err
	}
	out.Location = utc
	for _, layer := range []struct {
		source Source
		ws     Workspace
	}{{SourceEnv, env}, {SourceDatabase, stored}} {
		if layer.ws.Timezone != "" {
			loc, err := LoadZone(layer.ws.Timezone)
			if err != nil {
				return Effective{}, fmt.Errorf("%s time zone: %w", layer.source, err)
			}
			out.Timezone, out.Location, out.Sources["timezone"] = layer.ws.Timezone, loc, layer.source
		}
	}
	budget := querying.DefaultBudget()
	for _, name := range querying.BudgetSettings() {
		out.Sources[name] = SourceDefault
		for _, layer := range []struct {
			source Source
			ws     Workspace
		}{{SourceEnv, env}, {SourceDatabase, stored}} {
			if v := *layer.ws.Budget.Field(name); v != nil {
				*budget.Field(name) = *v
				out.Sources[name] = layer.source
			}
		}
	}
	if err := budget.Validate(); err != nil {
		return Effective{}, err
	}
	out.Budget = budget
	return out, nil
}

// IsConfigured reports whether anything in w is set.
func (w Workspace) IsConfigured() bool {
	if w.Timezone != "" {
		return true
	}
	for _, name := range querying.BudgetSettings() {
		if *w.Budget.Field(name) != nil {
			return true
		}
	}
	return false
}

// List renders the effective settings for the admin API, in a fixed order.
func (e Effective) List() List {
	out := List{Settings: []Setting{{Name: "timezone", Value: e.Timezone, Source: e.source("timezone")}}}
	for _, name := range querying.BudgetSettings() {
		out.Settings = append(out.Settings, Setting{Name: name, Value: *e.Budget.Field(name), Source: e.source(name)})
	}
	return out
}

func (e Effective) source(name string) Source {
	if s, ok := e.Sources[name]; ok {
		return s
	}
	return SourceDefault
}

// Names lists the setting names in their fixed order.
func Names() []string {
	return append([]string{"timezone"}, querying.BudgetSettings()...)
}

// Changed lists the names of the settings a patch would change, given what
// is currently stored, in the fixed order.
func (p Workspace) Changed(stored Workspace) []string {
	var out []string
	if p.Timezone != "" && p.Timezone != stored.Timezone {
		out = append(out, "timezone")
	}
	for _, name := range querying.BudgetSettings() {
		if v := *p.Budget.Field(name); v != nil && !sameInt(v, *stored.Budget.Field(name)) {
			out = append(out, name)
		}
	}
	return out
}

func sameInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Merge returns stored with the patch applied over it.
func (p Workspace) Merge(stored Workspace) Workspace {
	out := stored
	if p.Timezone != "" {
		out.Timezone = p.Timezone
	}
	for _, name := range querying.BudgetSettings() {
		if v := *p.Budget.Field(name); v != nil {
			*out.Budget.Field(name) = v
		}
	}
	return out
}
