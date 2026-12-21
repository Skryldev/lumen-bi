// Package charts is the saved-chart entity with visibility-based access.
package charts

import (
	"time"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// Visibility governs who can see a saved chart.
type Visibility string

// Visibility levels.
const (
	VisibilityPrivate   Visibility = "private"
	VisibilityWorkspace Visibility = "workspace"
)

// VizType enumerates the supported visualizations.
type VizType string

// Supported visualization types.
const (
	VizBar     VizType = "bar"
	VizLine    VizType = "line"
	VizArea    VizType = "area"
	VizPie     VizType = "pie"
	VizScatter VizType = "scatter"
	VizKPI     VizType = "kpi"
	VizTable   VizType = "table"
	VizPivot   VizType = "pivot"
)

// ValidViz reports whether the type is supported.
func ValidViz(v VizType) bool {
	switch v {
	case VizBar, VizLine, VizArea, VizPie, VizScatter, VizKPI, VizTable, VizPivot:
		return true
	}
	return false
}

// Chart is a saved question: spec + visualization choice.
type Chart struct {
	ID           string     `json:"id"`
	OwnerID      string     `json:"owner_id"`
	Name         string     `json:"name"`
	DataSourceID string     `json:"data_source_id"`
	VizType      VizType    `json:"viz_type"`
	Visibility   Visibility `json:"visibility"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Patch is the partial update; nil = unchanged.
type Patch struct {
	Name       *string
	VizType    *VizType
	Visibility *Visibility
}

// SpecJSON carries the raw QuerySpec document (validated by the query engine
// on load — the schema itself evolves with the semantic layer).
type SpecJSON struct {
	Model      string              `json:"model"`
	Measures   []string            `json:"measures,omitempty"`
	Dimensions []DimensionSpecJSON `json:"dimensions,omitempty"`
	Filters    []map[string]any    `json:"filters,omitempty"`
	Sort       []map[string]any    `json:"sort,omitempty"`
	Limit      int                 `json:"limit,omitempty"`
}

// DimensionSpecJSON is one grouping entry.
type DimensionSpecJSON struct {
	Name  string `json:"name"`
	Grain string `json:"grain,omitempty"`
}

// VizConfig is visualization settings (axis, colors, legend...) — schema-free
// JSON validated by the frontend.
type VizConfig = map[string]any

// Ensure semantic import is used (field-type constants referenced by UI hints).
var _ = semantic.FieldString
