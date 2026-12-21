package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/semantic"
)

// ModelSet is the full working (draft) semantic layer of one data source.
type ModelSet struct {
	Models     []semantic.Model
	Dimensions []semantic.Dimension
	Measures   []semantic.Measure
	Joins      []semantic.Join
}

// SemanticRepo persists the working semantic layer and published versions.
type SemanticRepo interface {
	CreateModel(ctx context.Context, m semantic.Model) (semantic.Model, error)
	GetModel(ctx context.Context, id string) (semantic.Model, error)
	GetModelByName(ctx context.Context, dataSourceID, name string) (semantic.Model, error)
	ListModels(ctx context.Context, dataSourceID string) ([]semantic.Model, error)
	UpdateModel(ctx context.Context, id string, patch SemanticModelPatch) (semantic.Model, error)
	DeleteModel(ctx context.Context, id string) error

	CreateDimension(ctx context.Context, d semantic.Dimension) (semantic.Dimension, error)
	ListDimensions(ctx context.Context, modelID string) ([]semantic.Dimension, error)
	UpdateDimension(ctx context.Context, id string, patch SemanticDimensionPatch) (semantic.Dimension, error)
	DeleteDimension(ctx context.Context, id string) error

	CreateMeasure(ctx context.Context, m semantic.Measure) (semantic.Measure, error)
	ListMeasures(ctx context.Context, modelID string) ([]semantic.Measure, error)
	UpdateMeasure(ctx context.Context, id string, patch SemanticMeasurePatch) (semantic.Measure, error)
	DeleteMeasure(ctx context.Context, id string) error

	CreateJoin(ctx context.Context, j semantic.Join) (semantic.Join, error)
	GetJoin(ctx context.Context, id string) (semantic.Join, error)
	ListJoins(ctx context.Context, dataSourceID string) ([]semantic.Join, error)
	UpdateJoin(ctx context.Context, id string, j semantic.Join) (semantic.Join, error)
	DeleteJoin(ctx context.Context, id string) error

	// Publish stores an immutable version (number = latest+1).
	Publish(ctx context.Context, v semantic.Version, payload []byte) (semantic.Version, error)
	// LatestVersion returns the highest published version (ErrNotFound when none).
	LatestVersion(ctx context.Context, dataSourceID string) (semantic.Version, error)
	// LoadVersion returns the payload bytes of a specific version.
	LoadVersion(ctx context.Context, dataSourceID string, number int) ([]byte, error)
}

// SemanticModelPatch is the partial model update; nil = unchanged.
type SemanticModelPatch struct {
	Name           *string
	LabelEn        *string
	LabelFa        *string
	Description    *string
	Hidden         *bool
	PrimaryKey     *string
	DefaultTimeDim *string
}

// SemanticDimensionPatch is the partial dimension update.
type SemanticDimensionPatch struct {
	Name    *string
	LabelEn *string
	LabelFa *string
	Type    *semantic.FieldType
	Column  *string
	Format  *string
	Hidden  *bool
}

// SemanticMeasurePatch is the partial measure update. Agg/Column/Derived are
// replace-semantics (nil = unchanged; pointers possibly empty = cleared).
type SemanticMeasurePatch struct {
	Name     *string
	LabelEn  *string
	LabelFa  *string
	Agg      *semantic.Aggregation
	Column   *string
	Format   *string
	Decimals *int
	Derived  *string
	Hidden   *bool
}
