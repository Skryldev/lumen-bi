// Package metrics is the governed Metric Registry: business-level
// calculations with validated formulas, dependency graphs, ownership and
// versioning. Metrics compose semantic measures and other metrics; formulas
// use the same safe expression AST as semantic derived measures.
package metrics

import (
	"fmt"
	"sort"
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// Status of a metric.
type Status string

// Metric lifecycle statuses.
const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// Format kinds mirror measure formatting.
type Format string

// Supported metric formats.
const (
	FormatNumber   Format = "number"
	FormatCurrency Format = "currency"
	FormatPercent  Format = "percent"
)

// Metric is a governed business calculation over semantic measures/metrics.
type Metric struct {
	ID           string    `json:"id"`
	DataSourceID string    `json:"data_source_id"`
	ModelID      string    `json:"model_id"`
	Name         string    `json:"name"`
	LabelEn      string    `json:"label_en"`
	LabelFa      string    `json:"label_fa"`
	Description  string    `json:"description"`
	Formula      string    `json:"formula"`
	Format       Format    `json:"format"`
	Unit         string    `json:"unit,omitempty"`
	Decimals     int       `json:"decimals"`
	Status       Status    `json:"status"`
	Version      int       `json:"version"`
	OwnerID      string    `json:"owner_id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// FormulaIdentRefs parses the formula and returns referenced metric names.
func (m Metric) FormulaIdentRefs() ([]string, error) {
	node, err := Parse(m.Formula)
	if err != nil {
		return nil, err
	}
	return CollectRefs(node), nil
}

// Validate checks the metric in isolation (name, format, formula parses).
// Dependency resolution happens against the registry set.
func (m Metric) Validate() error {
	if m.Name == "" {
		return fmt.Errorf("metric name is required")
	}
	if m.ModelID == "" {
		return fmt.Errorf("metric model_id is required")
	}
	if _, err := Parse(m.Formula); err != nil {
		return fmt.Errorf("invalid formula: %w", err)
	}
	switch m.Format {
	case FormatNumber, FormatCurrency, FormatPercent, "":
	default:
		return fmt.Errorf("unknown format %q", m.Format)
	}
	if m.Decimals < 0 || m.Decimals > 10 {
		return fmt.Errorf("decimals must be 0..10")
	}
	return nil
}

// Parse is the registry-local alias for the shared expression parser.
func Parse(input string) (semantic.ExprNode, error) {
	return semantic.ParseExpression(input)
}

// CollectRefs collects identifiers from an AST node.
func CollectRefs(node semantic.ExprNode) []string {
	return semantic.CollectIdents(node)
}

// DependencyGraph is the directed graph of metric -> metric references.
// References to names outside the metric set are semantic measure leaves.
type DependencyGraph struct {
	// name -> referenced names (metrics or semantic measures)
	refs map[string][]string
	// metric names in deterministic order
	names []string
	// semantic measure names that terminate reference chains
	leaves map[string]bool
}

// NewDependencyGraph builds the graph from metric formulas and the set of
// semantic measure names available as leaves.
func NewDependencyGraph(formulas map[string]string, leaves []string) *DependencyGraph {
	g := &DependencyGraph{refs: map[string][]string{}, leaves: map[string]bool{}}
	for _, leaf := range leaves {
		g.leaves[leaf] = true
	}
	for name, formula := range formulas {
		node, err := Parse(formula)
		if err != nil {
			g.refs[name] = nil
			continue
		}
		g.refs[name] = CollectRefs(node)
	}
	for name := range g.refs {
		g.names = append(g.names, name)
	}
	sort.Strings(g.names)
	return g
}

// NewDependencyGraphFromRefs builds the graph from references that are
// already resolved: refs maps each formula's name to the names it
// references, leaves are the names that terminate reference chains. The
// query planner uses this form once it has resolved formula identifiers
// against a semantic layer; ordering and cycle detection are shared with
// NewDependencyGraph.
func NewDependencyGraphFromRefs(refs map[string][]string, leaves []string) *DependencyGraph {
	g := &DependencyGraph{refs: map[string][]string{}, leaves: map[string]bool{}}
	for _, leaf := range leaves {
		g.leaves[leaf] = true
	}
	for name, list := range refs {
		g.refs[name] = append([]string(nil), list...)
	}
	for name := range g.refs {
		g.names = append(g.names, name)
	}
	sort.Strings(g.names)
	return g
}

// Dependencies returns direct dependencies of a metric.
func (g *DependencyGraph) Dependencies(name string) []string {
	return g.refs[name]
}

// CycleFrom detects whether a resolution path starting at name reaches a
// cycle. Returns the offending path for diagnostics.
func (g *DependencyGraph) CycleFrom(name string) ([]string, bool) {
	visited := map[string]bool{}
	onPath := map[string]bool{}
	var path []string
	var found []string
	var walk func(current string)
	walk = func(current string) {
		if found != nil {
			return
		}
		if onPath[current] {
			found = append(append([]string{}, path...), current)
			return
		}
		if visited[current] {
			return
		}
		visited[current] = true
		onPath[current] = true
		path = append(path, current)
		for _, dep := range g.refs[current] {
			walk(dep)
			if found != nil {
				return
			}
		}
		onPath[current] = false
		path = path[:len(path)-1]
	}
	walk(name)
	return found, found != nil
}

// ResolveOrder returns metrics in dependency-safe evaluation order
// (dependencies before dependents) for the given names. Unknown references
// are reported as errors. Cycles are reported as errors.
func (g *DependencyGraph) ResolveOrder(names []string) ([]string, error) {
	// First detect any cycle in the whole graph so errors are deterministic.
	for _, name := range g.names {
		if _, cyclic := g.CycleFrom(name); cyclic {
			return nil, fmt.Errorf("cyclic metric dependency involving %q", name)
		}
	}
	needed := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		if needed[name] || g.leaves[name] {
			return
		}
		if _, exists := g.refs[name]; !exists {
			return // unknown references reported by the caller
		}
		needed[name] = true
		for _, dep := range g.refs[name] {
			add(dep)
		}
	}
	for _, n := range names {
		if _, exists := g.refs[n]; !exists && !g.leaves[n] {
			return nil, fmt.Errorf("unknown metric or measure %q", n)
		}
		add(n)
	}
	// Detect missing references: a needed metric that references a name
	// which is neither a known metric, a known leaf, nor another needed
	// metric.
	for name := range needed {
		for _, dep := range g.refs[name] {
			if !g.leaves[dep] {
				if _, isMetric := g.refs[dep]; !isMetric {
					return nil, fmt.Errorf("metric %q references unknown metric or measure %q", name, dep)
				}
			}
		}
	}
	var order []string
	placed := map[string]bool{}
	for _, name := range g.names {
		if !needed[name] {
			continue
		}
		ready := true
		for _, dep := range g.refs[name] {
			if needed[dep] && !placed[dep] {
				ready = false
				break
			}
		}
		if ready {
			order = append(order, name)
			placed[name] = true
		}
	}
	// Iterate until stable (small graphs; deterministic by sorted names).
	for len(order) < len(needed) {
		progressed := false
		for _, name := range g.names {
			if placed[name] || !needed[name] {
				continue
			}
			ready := true
			for _, dep := range g.refs[name] {
				if needed[dep] && !placed[dep] {
					ready = false
					break
				}
			}
			if ready {
				order = append(order, name)
				placed[name] = true
				progressed = true
			}
		}
		if !progressed {
			return nil, fmt.Errorf("cyclic metric dependency prevents resolution")
		}
	}
	return order, nil
}

// Impact returns the set of metrics directly or transitively depending on
// the given metric (downstream impact analysis).
func (g *DependencyGraph) Impact(name string) []string {
	reverse := map[string][]string{}
	for _, metric := range g.names {
		for _, dep := range g.refs[metric] {
			reverse[dep] = append(reverse[dep], metric)
		}
	}
	seen := map[string]bool{}
	var out []string
	var walk func(current string)
	walk = func(current string) {
		for _, dependent := range reverse[current] {
			if seen[dependent] {
				continue
			}
			seen[dependent] = true
			out = append(out, dependent)
			walk(dependent)
		}
	}
	walk(name)
	sort.Strings(out)
	return out
}
