package semantic

import "fmt"

// Graph is the model join graph of one data source.
type Graph struct {
	// models by id
	Models map[string]*Model
	// adjacency: modelID -> joins
	Joins map[string][]Join
}

// NewGraph builds a graph from models and joins.
func NewGraph(models []Model, joins []Join) *Graph {
	g := &Graph{
		Models: make(map[string]*Model, len(models)),
		Joins:  make(map[string][]Join),
	}
	for i := range models {
		m := models[i]
		g.Models[m.ID] = &m
	}
	for _, j := range joins {
		g.Joins[j.ModelID] = append(g.Joins[j.ModelID], j)
	}
	return g
}

// JoinStep is one hop in a join path.
type JoinStep struct {
	FromModelID string
	ToModelID   string
	Join        Join
}

// Path is an ordered list of steps from the base model to a target model.
type Path struct {
	Steps []JoinStep
}

// FindPath finds a join path from base to target using BFS (shortest hop
// count). Returns an error when unreachable or cyclic (cycles are avoided by
// visited tracking; the shortest path cannot repeat a node).
func (g *Graph) FindPath(baseModelID, targetModelID string) (Path, error) {
	if baseModelID == targetModelID {
		return Path{}, nil
	}
	if _, ok := g.Models[targetModelID]; !ok {
		return Path{}, fmt.Errorf("unknown model %q", targetModelID)
	}
	type queueItem struct {
		modelID string
		path    Path
	}
	visited := map[string]bool{baseModelID: true}
	queue := []queueItem{{modelID: baseModelID}}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		for _, join := range g.Joins[item.modelID] {
			next := join.ToModelID
			if visited[next] {
				continue
			}
			step := JoinStep{FromModelID: item.modelID, ToModelID: next, Join: join}
			path := Path{Steps: append(append([]JoinStep{}, item.path.Steps...), step)}
			if next == targetModelID {
				return path, nil
			}
			visited[next] = true
			queue = append(queue, queueItem{modelID: next, path: path})
		}
	}
	return Path{}, fmt.Errorf("no join path from %q to %q", baseModelID, targetModelID)
}

// FanOutIssue describes why a join path could duplicate measure rows.
type FanOutIssue struct {
	Step JoinStep
	Why  string
}

// CheckFanOut guards against one-to-many steps on a measure path: a
// many_to_one step (fact → dimension) is safe; the reverse (dimension →
// fact, one_to_many) would multiply base rows and inflate SUM/AVG.
// count_distinct measures are immune.
func CheckFanOut(p Path, agg Aggregation) (FanOutIssue, bool) {
	if agg == AggCountDistinct {
		return FanOutIssue{}, false
	}
	for _, step := range p.Steps {
		if step.Join.Cardinality == "one_to_many" {
			return FanOutIssue{
				Step: step,
				Why: fmt.Sprintf(
					"join %q → %q is one_to_many: it would duplicate base rows and inflate %s measures",
					step.FromModelID, step.ToModelID, agg),
			}, true
		}
	}
	return FanOutIssue{}, false
}
