package querying

import (
	"fmt"
	"sort"
	"strings"
)

// Join cardinalities, stated from the declaring (From) model's side.
const (
	CardManyToOne = "many_to_one"
	CardOneToMany = "one_to_many"
	CardOneToOne  = "one_to_one"
)

// JoinEdge is one directed relationship between two models. It joins
// ToModel INTO FromModel on FromModel.FromColumn = ToModel.ToColumn.
// Cardinality is stated from the FromModel side: many_to_one means many
// FromModel rows match one ToModel row.
type JoinEdge struct {
	ID          string `json:"id"`
	FromModel   string `json:"from_model"`
	ToModel     string `json:"to_model"`
	Type        string `json:"type"` // left | inner
	Cardinality string `json:"cardinality"`
	FromColumn  string `json:"from_column"`
	ToColumn    string `json:"to_column"`
}

// label names a relationship the way a person reads it — by its models and
// key columns — rather than by its identifier, which is a UUID in a real
// deployment. The identifier stays available in the details of an error.
func (e JoinEdge) label() string {
	return fmt.Sprintf("%s → %s (%s.%s = %s.%s)", e.FromModel, e.ToModel, e.FromModel, e.FromColumn, e.ToModel, e.ToColumn)
}

// reversedCardinality is the cardinality seen when an edge is traversed
// from ToModel to FromModel.
func reversedCardinality(c string) string {
	switch c {
	case CardManyToOne:
		return CardOneToMany
	case CardOneToMany:
		return CardManyToOne
	default:
		return c
	}
}

// Diagnostic is a non-fatal observation about a plan: something the user
// or a model author should know, but that does not stop the query.
type Diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // info | warning
	Message  string `json:"message"`
}

func diag(code, severity, format string, args ...any) Diagnostic {
	return Diagnostic{Code: code, Severity: severity, Message: fmt.Sprintf(format, args...)}
}

// arc is an edge seen in one traversal direction.
type arc struct {
	edge    JoinEdge
	forward bool // FromModel → ToModel as declared
	from    string
	to      string
}

// cardinality is the effective cardinality of the hop in traversal
// direction: going backwards through a many_to_one is a one_to_many.
func (a arc) cardinality() string {
	if a.forward {
		return a.edge.Cardinality
	}
	return reversedCardinality(a.edge.Cardinality)
}

// JoinStep is one hop of a resolved join path.
type JoinStep struct {
	Edge        JoinEdge `json:"edge"`
	Forward     bool     `json:"forward"`
	FromModel   string   `json:"from_model"`
	ToModel     string   `json:"to_model"`
	Cardinality string   `json:"cardinality"`
	// ToSchema and ToTable are the physical table of ToModel, filled when
	// the step is resolved against a semantic layer.
	ToSchema string `json:"to_schema,omitempty"`
	ToTable  string `json:"to_table"`
}

func (a arc) step() JoinStep {
	return JoinStep{Edge: a.edge, Forward: a.forward, FromModel: a.from, ToModel: a.to, Cardinality: a.cardinality()}
}

// label names the hop as the query traverses it — from the model it is
// reached from to the model it reaches — with the join condition. The
// identifier stays in the details. Traversed backwards the cardinality is
// the traversal's, so the message reads the way the plan does.
func (s JoinStep) label() string {
	return fmt.Sprintf("%s → %s (%s.%s = %s.%s)", s.FromModel, s.ToModel, s.Edge.FromModel, s.Edge.FromColumn, s.Edge.ToModel, s.Edge.ToColumn)
}

// maxCandidates bounds how many equally short paths are enumerated and
// reported for an ambiguous target.
const maxCandidates = 16

// maxAlternativePaths bounds the search for longer, unused paths.
const maxAlternativePaths = 8

// JoinGraph is the relationship graph of one semantic version rooted at the
// query's base model. Every relationship is traversable in both directions;
// traversing one backwards flips its cardinality.
//
// Resolution is deterministic and independent of declaration order: the
// unique shortest path wins, equal shortest paths are an error, and the
// emitted steps are ordered from the base outwards, then by model name.
type JoinGraph struct {
	base   string
	models map[string]bool
	arcs   map[string][]arc
	cycles [][]string
	diags  []Diagnostic
	// dropped lists relationships that could not be used, with the reason.
	// They do not break unrelated queries; a query that needs one of their
	// models reports the definition error.
	dropped []droppedEdge
}

type droppedEdge struct {
	edge   JoinEdge
	reason string
}

// touches reports whether a dropped relationship involves the model.
func (d droppedEdge) touches(model string) bool {
	return d.edge.FromModel == model || d.edge.ToModel == model
}

// definitionError explains why no path to model exists, when a dropped
// relationship involves it.
func (g *JoinGraph) definitionError(model string) error {
	names := sortedModelNames(g.models)
	for _, name := range names {
		for _, d := range g.dropped {
			if !d.touches(model) || !d.touches(name) {
				continue
			}
			return planErrDetail(CodeJoinDefinition, "no usable relationship connects %q to %q: the relationship %s is ignored because %s",
				[]any{"model", model, "base", g.base, "relationship", d.edge.ID, "reason", d.reason}, model, g.base, d.edge.label(), d.reason)
		}
	}
	return nil
}

func sortedModelNames(models map[string]bool) []string {
	out := make([]string, 0, len(models))
	for m := range models {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// NewJoinGraph validates the relationships and builds the adjacency.
func NewJoinGraph(base string, models []string, edges []JoinEdge) (*JoinGraph, error) {
	g := &JoinGraph{base: base, models: map[string]bool{}, arcs: map[string][]arc{}}
	for _, m := range models {
		g.models[m] = true
	}
	if !g.models[base] {
		return nil, planErr(CodeUnknownModel, "unknown model %q", base)
	}
	seenIDs := map[string]bool{}
	seenPairs := map[string]bool{}
	ordered := append([]JoinEdge(nil), edges...)
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		return a.FromModel < b.FromModel || (a.FromModel == b.FromModel && a.ToModel < b.ToModel) ||
			(a.FromModel == b.FromModel && a.ToModel == b.ToModel && a.FromColumn+a.ToColumn+a.ID < b.FromColumn+b.ToColumn+b.ID)
	})
	for _, e := range ordered {
		drop := func(reason string) {
			g.dropped = append(g.dropped, droppedEdge{edge: e, reason: reason})
			g.diags = append(g.diags, diag("join_ignored", "warning", "the relationship %s is ignored: %s", e.label(), reason))
		}
		if !g.models[e.FromModel] || !g.models[e.ToModel] {
			// A relationship to a model outside this version (left over
			// from a deleted model) cannot be traversed.
			drop("it connects a model that does not exist in this semantic version")
			continue
		}
		if e.Cardinality != CardManyToOne && e.Cardinality != CardOneToMany && e.Cardinality != CardOneToOne {
			drop(fmt.Sprintf("its cardinality %q is unknown", e.Cardinality))
			continue
		}
		if e.Type != "left" && e.Type != "inner" {
			drop(fmt.Sprintf("its join type %q is unknown", e.Type))
			continue
		}
		bad := ""
		for _, col := range []string{e.FromColumn, e.ToColumn} {
			if _, err := quoteIdent(col); err != nil {
				bad = col
			}
		}
		if bad != "" {
			drop(fmt.Sprintf("its key column %q is not a valid identifier", bad))
			continue
		}
		if e.ID != "" && seenIDs[e.ID] {
			drop("the same relationship is declared twice")
			continue
		}
		seenIDs[e.ID] = true
		pair := e.FromModel + "\x00" + e.ToModel + "\x00" + e.FromColumn + "\x00" + e.ToColumn
		if seenPairs[pair] {
			drop(fmt.Sprintf("the same relationship from %q to %q on %q = %q is declared twice", e.FromModel, e.ToModel, e.FromColumn, e.ToColumn))
			continue
		}
		seenPairs[pair] = true
		if e.FromModel == e.ToModel {
			// A self-relationship needs role-playing aliases, which the
			// field addressing does not have. It is reported, never used.
			g.diags = append(g.diags, diag("self_join_unsupported", "warning",
				"the relationship %s joins a model to itself; self-joins are not traversed", e.label()))
			continue
		}
		g.arcs[e.FromModel] = append(g.arcs[e.FromModel], arc{edge: e, forward: true, from: e.FromModel, to: e.ToModel})
		g.arcs[e.ToModel] = append(g.arcs[e.ToModel], arc{edge: e, forward: false, from: e.ToModel, to: e.FromModel})
	}
	for node := range g.arcs {
		list := g.arcs[node]
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.to != b.to {
				return a.to < b.to
			}
			if a.edge.FromColumn != b.edge.FromColumn {
				return a.edge.FromColumn < b.edge.FromColumn
			}
			if a.edge.ToColumn != b.edge.ToColumn {
				return a.edge.ToColumn < b.edge.ToColumn
			}
			return a.forward && !b.forward
		})
		g.arcs[node] = list
	}
	g.cycles = findCycles(base, ordered)
	for _, c := range g.cycles {
		g.diags = append(g.diags, diag("join_cycle", "warning", "relationship cycle: %s", strings.Join(c, " → ")))
	}
	sort.SliceStable(g.diags, func(i, j int) bool { return g.diags[i].Message < g.diags[j].Message })
	return g, nil
}

// Diagnostics returns the non-fatal observations about the graph.
func (g *JoinGraph) Diagnostics() []Diagnostic { return append([]Diagnostic(nil), g.diags...) }

// Cycles returns the relationship cycles found, each as a loop of model
// names (first equals last).
func (g *JoinGraph) Cycles() [][]string { return append([][]string(nil), g.cycles...) }

// findCycles reports directed cycles among declared relationships with an
// iterative depth-first search (colours white/grey/black).
func findCycles(base string, edges []JoinEdge) [][]string {
	adj := map[string][][]string{} // node → {next, id}
	nodes := map[string]bool{base: true}
	for _, e := range edges {
		if e.FromModel == e.ToModel {
			continue
		}
		adj[e.FromModel] = append(adj[e.FromModel], []string{e.ToModel, e.ID})
		nodes[e.FromModel] = true
		nodes[e.ToModel] = true
	}
	for n := range adj {
		list := adj[n]
		sort.Slice(list, func(i, j int) bool {
			if list[i][0] != list[j][0] {
				return list[i][0] < list[j][0]
			}
			return list[i][1] < list[j][1]
		})
		adj[n] = list
	}
	names := make([]string, 0, len(nodes))
	for n := range nodes {
		names = append(names, n)
	}
	sort.Strings(names)

	const white, grey, black = 0, 1, 2
	color := map[string]int{}
	var stack []string
	var cycles [][]string
	seen := map[string]bool{}
	var visit func(string)
	visit = func(n string) {
		color[n] = grey
		stack = append(stack, n)
		for _, step := range adj[n] {
			next := step[0]
			switch color[next] {
			case white:
				visit(next)
			case grey:
				// Back edge: the stack from `next` onwards is a cycle.
				for i, s := range stack {
					if s == next {
						cycle := append(append([]string{}, stack[i:]...), next)
						key := cycleKey(cycle)
						if !seen[key] {
							seen[key] = true
							cycles = append(cycles, cycle)
						}
						break
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
	}
	for _, n := range names {
		if color[n] == white {
			visit(n)
		}
	}
	sort.Slice(cycles, func(i, j int) bool {
		if len(cycles[i]) != len(cycles[j]) {
			return len(cycles[i]) < len(cycles[j])
		}
		for k := range cycles[i] {
			if cycles[i][k] != cycles[j][k] {
				return cycles[i][k] < cycles[j][k]
			}
		}
		return false
	})
	return cycles
}

// cycleKey canonicalises a cycle for de-duplication regardless of its
// starting point.
func cycleKey(cycle []string) string {
	best := ""
	for i := 0; i < len(cycle)-1; i++ {
		rotated := append(append([]string{}, cycle[i:len(cycle)-1]...), cycle[:i]...)
		key := strings.Join(rotated, "\x00")
		if best == "" || key < best {
			best = key
		}
	}
	return best
}

// shortestPaths runs a level-order search from the base and returns every
// shortest path (as arcs) to target, most maxCandidates.
func (g *JoinGraph) shortestPaths(target string) [][]arc {
	depth := map[string]int{g.base: 0}
	preds := map[string][]arc{} // incoming arcs on a shortest path
	frontier := []string{g.base}
	for len(frontier) > 0 {
		if d, ok := depth[target]; ok && d < depth[frontier[0]] {
			break
		}
		var next []string
		for _, node := range frontier {
			for _, a := range g.arcs[node] {
				if a.to == g.base {
					continue // never re-enter the base; paths are simple
				}
				if d, seen := depth[a.to]; !seen {
					depth[a.to] = depth[node] + 1
					preds[a.to] = []arc{a}
					next = append(next, a.to)
				} else if d == depth[node]+1 {
					preds[a.to] = append(preds[a.to], a)
				}
			}
		}
		frontier = next
	}
	if _, ok := depth[target]; !ok {
		return nil
	}
	// Walk backwards from the target over the predecessor arcs; each arc's
	// `from` is the predecessor, so the arcs are collected in reverse.
	var paths [][]arc
	var walk func(node string, rev []arc)
	walk = func(node string, rev []arc) {
		if len(paths) >= maxCandidates {
			return
		}
		if node == g.base {
			path := make([]arc, len(rev))
			for i, a := range rev {
				path[len(rev)-1-i] = a
			}
			paths = append(paths, path)
			return
		}
		for _, a := range preds[node] {
			walk(a.from, append(rev, a))
		}
	}
	walk(target, nil)
	sort.Slice(paths, func(i, j int) bool { return lessArcPath(paths[i], paths[j]) })
	return paths
}

func lessArcPath(a, b []arc) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		x, y := a[i], b[i]
		if x.to != y.to {
			return x.to < y.to
		}
		if x.edge.FromColumn != y.edge.FromColumn {
			return x.edge.FromColumn < y.edge.FromColumn
		}
		if x.edge.ToColumn != y.edge.ToColumn {
			return x.edge.ToColumn < y.edge.ToColumn
		}
		if x.forward != y.forward {
			return x.forward && !y.forward
		}
	}
	return len(a) < len(b)
}

// longerPaths counts simple paths to target that are longer than the
// shortest one, up to maxAlternativePaths, and at most two hops longer.
func (g *JoinGraph) longerPaths(target string, shortest int) int {
	if shortest == 0 {
		return 0
	}
	found := 0
	var walk func(node string, hops int, visited map[string]bool)
	walk = func(node string, hops int, visited map[string]bool) {
		if found >= maxAlternativePaths || hops > shortest+2 {
			return
		}
		for _, a := range g.arcs[node] {
			if a.to == g.base || visited[a.to] {
				continue
			}
			if a.to == target {
				if hops+1 > shortest {
					found++
				}
				continue
			}
			visited[a.to] = true
			walk(a.to, hops+1, visited)
			delete(visited, a.to)
		}
	}
	walk(g.base, 0, map[string]bool{g.base: true})
	return found
}

// pathLabel renders a path for error messages and diagnostics:
// base -(from_col = to_col)-> model …
func (g *JoinGraph) pathLabel(path []arc) string {
	parts := []string{g.base}
	for _, a := range path {
		parts = append(parts, fmt.Sprintf("-(%s = %s)-> %s", a.edge.FromColumn, a.edge.ToColumn, a.to))
	}
	return strings.Join(parts, " ")
}

// JoinSet is the resolved join structure of a query.
type JoinSet struct {
	// Steps are ordered from the base model outwards, then by model name.
	Steps []JoinStep `json:"steps"`
	// Alternatives counts longer paths that existed but were not chosen.
	Alternatives int `json:"alternatives_ignored"`
	// Cycles are the relationship cycles present in the graph.
	Cycles [][]string `json:"cycles,omitempty"`

	diags []Diagnostic
}

// Diagnostics returns the graph's non-fatal observations.
func (s *JoinSet) Diagnostics() []Diagnostic { return append([]Diagnostic(nil), s.diags...) }

// Resolve picks one path to every needed model. needed lists model names
// the query references; hints maps a model to an explicit path of model
// names starting right after the base (Spec.JoinPaths). A hint settles an
// ambiguity; without one, an ambiguous model is an error.
func (g *JoinGraph) Resolve(needed []string, hints map[string][]string) (*JoinSet, error) {
	targets := make([]string, 0, len(needed))
	seen := map[string]bool{}
	for _, m := range needed {
		if m == g.base || seen[m] {
			continue
		}
		seen[m] = true
		targets = append(targets, m)
	}
	sort.Strings(targets)
	for t := range hints {
		if !seen[t] {
			return nil, planErrDetail(CodeInvalidJoinHint, "an explicit join path is given for %q, which the query does not reference", []any{"model", t}, t)
		}
	}

	incoming := map[string]arc{} // model → the arc that joins it
	set := &JoinSet{Steps: []JoinStep{}, diags: g.diags}
	for _, t := range targets {
		if via, ok := hints[t]; ok {
			arcs, err := g.hintArcs(via, t)
			if err != nil {
				return nil, err
			}
			for _, a := range arcs {
				if err := g.claim(incoming, a); err != nil {
					return nil, err
				}
			}
			continue
		}
		paths := g.shortestPaths(t)
		if len(paths) == 0 {
			if err := g.definitionError(t); err != nil {
				return nil, err
			}
			return nil, planErrDetail(CodeNoJoinPath, "model %q is not connected to %q by any relationship", []any{"model", t, "base", g.base}, t, g.base)
		}
		if len(paths) > 1 {
			labels := make([]any, 0, len(paths))
			for _, p := range paths {
				labels = append(labels, g.pathLabel(p))
			}
			return nil, planErrDetail(CodeAmbiguousJoin,
				"%d equally short join paths connect %q to %q; set join_paths to choose one", []any{"model", t, "candidates", labels},
				len(paths), g.base, t)
		}
		for _, a := range paths[0] {
			if err := g.claim(incoming, a); err != nil {
				return nil, err
			}
		}
		set.Alternatives += g.longerPaths(t, len(paths[0]))
	}

	// Order from the base outwards. At each level take the smallest model
	// name first, so the order never depends on declaration order.
	joined := map[string]bool{g.base: true}
	frontier := []string{g.base}
	for len(incoming) > 0 {
		var level []string
		for _, node := range frontier {
			for m, a := range incoming {
				if !joined[m] && a.from == node {
					level = append(level, m)
				}
			}
		}
		if len(level) == 0 {
			// Cannot happen for a union of paths rooted at the base; kept
			// as a guard against an infinite loop.
			return nil, planErr(CodeJoinConflict, "join paths do not form a tree rooted at %q", g.base)
		}
		sort.Strings(level)
		for _, m := range level {
			set.Steps = append(set.Steps, incoming[m].step())
			joined[m] = true
			delete(incoming, m)
		}
		frontier = level
	}
	if len(g.cycles) > 0 {
		set.Cycles = g.Cycles()
	}
	return set, nil
}

// claim records the arc that joins a model, refusing a second, different
// arc into the same model.
func (g *JoinGraph) claim(incoming map[string]arc, a arc) error {
	if prev, ok := incoming[a.to]; ok {
		if prev.edge == a.edge && prev.forward == a.forward {
			return nil // shared prefix of two paths
		}
		return planErrDetail(CodeJoinConflict,
			"%q is reached through two different relationships (%q and %q); make the join paths consistent",
			[]any{"model", a.to, "first", prev.edge.ID, "second", a.edge.ID}, a.to, prev.edge.ID, a.edge.ID)
	}
	incoming[a.to] = a
	return nil
}

// hintArcs validates an explicit path and returns its arcs from the base.
//
// An entry names the next model. When several relationships join the same
// two models, the entry may pin one as "model#relationshipId".
func (g *JoinGraph) hintArcs(via []string, target string) ([]arc, error) {
	invalid := func(reason string, kv []any) error {
		if kv == nil {
			kv = []any{}
		}
		return planErrDetail(CodeInvalidJoinHint, "explicit join path to %q is invalid: %s",
			append([]any{"model", target, "path", via}, kv...), target, reason)
	}
	if len(via) == 0 {
		return nil, invalid("it is empty", nil)
	}
	lastModel, _, _ := strings.Cut(via[len(via)-1], "#")
	if lastModel != target {
		return nil, invalid(fmt.Sprintf("it ends at %q", lastModel), nil)
	}
	arcs := make([]arc, 0, len(via))
	node := g.base
	visited := map[string]bool{g.base: true}
	for _, entry := range via {
		next, wantID, pinned := strings.Cut(entry, "#")
		if visited[next] {
			return nil, invalid(fmt.Sprintf("it visits %q twice", next), nil)
		}
		var candidates []arc
		for _, a := range g.arcs[node] {
			if a.to == next && (!pinned || a.edge.ID == wantID) {
				candidates = append(candidates, a)
			}
		}
		if len(candidates) == 0 {
			return nil, invalid(fmt.Sprintf("no relationship connects %q to %q", node, next), nil)
		}
		if len(candidates) > 1 {
			labels := make([]any, 0, len(candidates))
			for _, c := range candidates {
				labels = append(labels, fmt.Sprintf("%s#%s (%s = %s)", next, c.edge.ID, c.edge.FromColumn, c.edge.ToColumn))
			}
			return nil, invalid(fmt.Sprintf("%d relationships connect %q to %q; name one as model#relationship", len(candidates), node, next),
				[]any{"candidates", labels})
		}
		visited[next] = true
		arcs = append(arcs, candidates[0])
		node = next
	}
	return arcs, nil
}

// FanOut returns the first step whose effective cardinality is one_to_many.
func (s *JoinSet) FanOut() (JoinStep, bool) {
	for _, step := range s.Steps {
		if step.Cardinality == CardOneToMany {
			return step, true
		}
	}
	return JoinStep{}, false
}

// Models lists the joined models in step order.
func (s *JoinSet) Models() []string {
	out := make([]string, 0, len(s.Steps))
	for _, step := range s.Steps {
		out = append(out, step.ToModel)
	}
	return out
}
