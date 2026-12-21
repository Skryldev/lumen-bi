package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/semantic"
	"github.com/lumenbi/backend/internal/ports"
)

// SemanticRepo implements ports.SemanticRepo over sqlc queries.
type SemanticRepo struct {
	q *Queries
}

var _ ports.SemanticRepo = (*SemanticRepo)(nil)

// NewSemanticRepo exposes the semantic repository.
func NewSemanticRepo(db DBTX) *SemanticRepo {
	return &SemanticRepo{q: New(db)}
}

// ---- mapping -----------------------------------------------------------------

func modelToDomain(r SemanticModel) semantic.Model {
	return semantic.Model{
		ID:             r.ID.String(),
		DataSourceID:   r.DataSourceID.String(),
		Name:           r.Name,
		TableSchema:    r.TableSchema,
		TableName:      r.TableName,
		LabelEn:        r.LabelEn,
		LabelFa:        r.LabelFa,
		Description:    r.Description,
		Hidden:         r.Hidden,
		PrimaryKey:     strPtr(r.PrimaryKey),
		DefaultTimeDim: strPtr(r.DefaultTimeDimension),
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}

func dimensionToDomain(r SemanticDimension) semantic.Dimension {
	return semantic.Dimension{
		ID:        r.ID.String(),
		ModelID:   r.ModelID.String(),
		Name:      r.Name,
		LabelEn:   r.LabelEn,
		LabelFa:   r.LabelFa,
		Type:      semantic.FieldType(r.Type),
		Column:    r.ColumnName,
		Format:    r.Format,
		Hidden:    r.Hidden,
		CreatedAt: r.CreatedAt,
	}
}

func measureToDomain(r SemanticMeasure) semantic.Measure {
	return semantic.Measure{
		ID:        r.ID.String(),
		ModelID:   r.ModelID.String(),
		Name:      r.Name,
		LabelEn:   r.LabelEn,
		LabelFa:   r.LabelFa,
		Agg:       semantic.Aggregation(strPtr(r.Agg)),
		Column:    strPtr(r.ColumnName),
		Format:    r.Format,
		Decimals:  int(r.Decimals),
		Derived:   strPtr(r.Derived),
		Hidden:    r.Hidden,
		CreatedAt: r.CreatedAt,
	}
}

func joinToDomain(r SemanticJoin) semantic.Join {
	return semantic.Join{
		ID:          r.ID.String(),
		ModelID:     r.ModelID.String(),
		ToModelID:   r.ToModelID.String(),
		Type:        r.Type,
		Cardinality: r.Cardinality,
		FromColumn:  r.FromColumn,
		ToColumn:    r.ToColumn,
	}
}

// ---- models -------------------------------------------------------------------

// CreateModel implements the corresponding port method.
func (r *SemanticRepo) CreateModel(ctx context.Context, m semantic.Model) (semantic.Model, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return semantic.Model{}, err
	}
	dsID, err := uuid.Parse(m.DataSourceID)
	if err != nil {
		return semantic.Model{}, err
	}
	row, err := r.q.CreateSemanticModel(ctx, CreateSemanticModelParams{
		ID: id, DataSourceID: dsID, Name: m.Name, TableSchema: m.TableSchema,
		TableName: m.TableName, LabelEn: m.LabelEn, LabelFa: m.LabelFa,
		Description: m.Description, Hidden: m.Hidden,
		PrimaryKey:           ptrStr(m.PrimaryKey),
		DefaultTimeDimension: ptrStr(m.DefaultTimeDim),
	})
	if err != nil {
		return semantic.Model{}, err
	}
	return modelToDomain(row), nil
}

// GetModel implements the corresponding port method.
func (r *SemanticRepo) GetModel(ctx context.Context, id string) (semantic.Model, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Model{}, ports.ErrNotFound
	}
	row, err := r.q.GetSemanticModel(ctx, parsed)
	if err != nil {
		return semantic.Model{}, mapNotFound(err)
	}
	return modelToDomain(row), nil
}

// GetModelByName implements the corresponding port method.
func (r *SemanticRepo) GetModelByName(ctx context.Context, dataSourceID, name string) (semantic.Model, error) {
	dsID, err := uuid.Parse(dataSourceID)
	if err != nil {
		return semantic.Model{}, ports.ErrNotFound
	}
	row, err := r.q.GetSemanticModelByName(ctx, GetSemanticModelByNameParams{DataSourceID: dsID, Name: name})
	if err != nil {
		return semantic.Model{}, mapNotFound(err)
	}
	return modelToDomain(row), nil
}

// ListModels implements the corresponding port method.
func (r *SemanticRepo) ListModels(ctx context.Context, dataSourceID string) ([]semantic.Model, error) {
	dsID, err := uuid.Parse(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListSemanticModels(ctx, dsID)
	if err != nil {
		return nil, err
	}
	out := make([]semantic.Model, 0, len(rows))
	for _, row := range rows {
		out = append(out, modelToDomain(row))
	}
	return out, nil
}

// UpdateModel implements the corresponding port method.
func (r *SemanticRepo) UpdateModel(ctx context.Context, id string, patch ports.SemanticModelPatch) (semantic.Model, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Model{}, ports.ErrNotFound
	}
	current, err := r.q.GetSemanticModel(ctx, parsed)
	if err != nil {
		return semantic.Model{}, mapNotFound(err)
	}
	cur := modelToDomain(current)

	name := applyStr(patch.Name, cur.Name)
	labelEn := applyStr(patch.LabelEn, cur.LabelEn)
	labelFa := applyStr(patch.LabelFa, cur.LabelFa)
	description := applyStr(patch.Description, cur.Description)
	hidden := cur.Hidden
	if patch.Hidden != nil {
		hidden = *patch.Hidden
	}
	pk := applyStr(patch.PrimaryKey, cur.PrimaryKey)
	dtd := applyStr(patch.DefaultTimeDim, cur.DefaultTimeDim)

	row, err := r.q.UpdateSemanticModel(ctx, UpdateSemanticModelParams{
		ID: parsed, Name: name, LabelEn: labelEn, LabelFa: labelFa,
		Description: description, Hidden: hidden,
		PrimaryKey:           ptrStr(pk),
		DefaultTimeDimension: ptrStr(dtd),
	})
	if err != nil {
		return semantic.Model{}, mapNotFound(err)
	}
	return modelToDomain(row), nil
}

// DeleteModel implements the corresponding port method.
func (r *SemanticRepo) DeleteModel(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteSemanticModel(ctx, parsed)
}

// ---- dimensions -----------------------------------------------------------------

// CreateDimension implements the corresponding port method.
func (r *SemanticRepo) CreateDimension(ctx context.Context, d semantic.Dimension) (semantic.Dimension, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return semantic.Dimension{}, err
	}
	modelID, err := uuid.Parse(d.ModelID)
	if err != nil {
		return semantic.Dimension{}, err
	}
	row, err := r.q.CreateSemanticDimension(ctx, CreateSemanticDimensionParams{
		ID: id, ModelID: modelID, Name: d.Name, LabelEn: d.LabelEn, LabelFa: d.LabelFa,
		Type: string(d.Type), ColumnName: d.Column, Format: d.Format, Hidden: d.Hidden,
	})
	if err != nil {
		return semantic.Dimension{}, err
	}
	return dimensionToDomain(row), nil
}

// ListDimensions implements the corresponding port method.
func (r *SemanticRepo) ListDimensions(ctx context.Context, modelID string) ([]semantic.Dimension, error) {
	parsed, err := uuid.Parse(modelID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListDimensionsByModel(ctx, parsed)
	if err != nil {
		return nil, err
	}
	out := make([]semantic.Dimension, 0, len(rows))
	for _, row := range rows {
		out = append(out, dimensionToDomain(row))
	}
	return out, nil
}

// UpdateDimension implements the corresponding port method.
func (r *SemanticRepo) UpdateDimension(ctx context.Context, id string, patch ports.SemanticDimensionPatch) (semantic.Dimension, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Dimension{}, ports.ErrNotFound
	}
	current, err := r.q.GetSemanticDimension(ctx, parsed)
	if err != nil {
		return semantic.Dimension{}, mapNotFound(err)
	}
	cur := dimensionToDomain(current)

	name := applyStr(patch.Name, cur.Name)
	labelEn := applyStr(patch.LabelEn, cur.LabelEn)
	labelFa := applyStr(patch.LabelFa, cur.LabelFa)
	typ := cur.Type
	if patch.Type != nil {
		typ = *patch.Type
	}
	column := applyStr(patch.Column, cur.Column)
	format := applyStr(patch.Format, cur.Format)
	hidden := cur.Hidden
	if patch.Hidden != nil {
		hidden = *patch.Hidden
	}

	row, err := r.q.UpdateSemanticDimension(ctx, UpdateSemanticDimensionParams{
		ID: parsed, Name: name, LabelEn: labelEn, LabelFa: labelFa,
		Type: string(typ), ColumnName: column, Format: format, Hidden: hidden,
	})
	if err != nil {
		return semantic.Dimension{}, mapNotFound(err)
	}
	return dimensionToDomain(row), nil
}

func applyStr(patch *string, current string) string {
	if patch != nil {
		return *patch
	}
	return current
}

// DeleteDimension implements the corresponding port method.
func (r *SemanticRepo) DeleteDimension(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteSemanticDimension(ctx, parsed)
}

// ---- measures -----------------------------------------------------------------

// CreateMeasure implements the corresponding port method.
func (r *SemanticRepo) CreateMeasure(ctx context.Context, m semantic.Measure) (semantic.Measure, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return semantic.Measure{}, err
	}
	modelID, err := uuid.Parse(m.ModelID)
	if err != nil {
		return semantic.Measure{}, err
	}
	var agg *string
	if m.Agg != "" {
		a := string(m.Agg)
		agg = &a
	}
	row, err := r.q.CreateSemanticMeasure(ctx, CreateSemanticMeasureParams{
		ID: id, ModelID: modelID, Name: m.Name, LabelEn: m.LabelEn, LabelFa: m.LabelFa,
		Agg: agg, ColumnName: ptrStr(m.Column), Format: m.Format, Decimals: int32(m.Decimals),
		Derived: ptrStr(m.Derived), Hidden: m.Hidden,
	})
	if err != nil {
		return semantic.Measure{}, err
	}
	return measureToDomain(row), nil
}

// ListMeasures implements the corresponding port method.
func (r *SemanticRepo) ListMeasures(ctx context.Context, modelID string) ([]semantic.Measure, error) {
	parsed, err := uuid.Parse(modelID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListMeasuresByModel(ctx, parsed)
	if err != nil {
		return nil, err
	}
	out := make([]semantic.Measure, 0, len(rows))
	for _, row := range rows {
		out = append(out, measureToDomain(row))
	}
	return out, nil
}

// UpdateMeasure implements the corresponding port method.
func (r *SemanticRepo) UpdateMeasure(ctx context.Context, id string, patch ports.SemanticMeasurePatch) (semantic.Measure, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Measure{}, ports.ErrNotFound
	}
	current, err := r.q.GetSemanticMeasure(ctx, parsed)
	if err != nil {
		return semantic.Measure{}, mapNotFound(err)
	}
	cur := measureToDomain(current)

	name := applyStr(patch.Name, cur.Name)
	labelEn := applyStr(patch.LabelEn, cur.LabelEn)
	labelFa := applyStr(patch.LabelFa, cur.LabelFa)
	agg := cur.Agg
	if patch.Agg != nil {
		agg = *patch.Agg
	}
	column := applyStr(patch.Column, cur.Column)
	format := applyStr(patch.Format, cur.Format)
	decimals := cur.Decimals
	if patch.Decimals != nil {
		decimals = *patch.Decimals
	}
	derived := applyStr(patch.Derived, cur.Derived)
	hidden := cur.Hidden
	if patch.Hidden != nil {
		hidden = *patch.Hidden
	}

	var aggPtr *string
	if agg != "" {
		a := string(agg)
		aggPtr = &a
	}
	row, err := r.q.UpdateSemanticMeasure(ctx, UpdateSemanticMeasureParams{
		ID: parsed, Name: name, LabelEn: labelEn, LabelFa: labelFa,
		Agg: aggPtr, ColumnName: ptrStr(column), Format: format, Decimals: int32(decimals),
		Derived: ptrStr(derived), Hidden: hidden,
	})
	if err != nil {
		return semantic.Measure{}, mapNotFound(err)
	}
	return measureToDomain(row), nil
}

// DeleteMeasure implements the corresponding port method.
func (r *SemanticRepo) DeleteMeasure(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteSemanticMeasure(ctx, parsed)
}

// ---- joins -----------------------------------------------------------------

// CreateJoin implements the corresponding port method.
func (r *SemanticRepo) CreateJoin(ctx context.Context, j semantic.Join) (semantic.Join, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return semantic.Join{}, err
	}
	modelID, err := uuid.Parse(j.ModelID)
	if err != nil {
		return semantic.Join{}, err
	}
	toID, err := uuid.Parse(j.ToModelID)
	if err != nil {
		return semantic.Join{}, err
	}
	row, err := r.q.CreateSemanticJoin(ctx, CreateSemanticJoinParams{
		ID: id, ModelID: modelID, ToModelID: toID, Type: j.Type,
		Cardinality: j.Cardinality, FromColumn: j.FromColumn, ToColumn: j.ToColumn,
	})
	if err != nil {
		return semantic.Join{}, err
	}
	return joinToDomain(row), nil
}

// GetJoin implements the corresponding port method.
func (r *SemanticRepo) GetJoin(ctx context.Context, id string) (semantic.Join, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Join{}, ports.ErrNotFound
	}
	row, err := r.q.GetSemanticJoin(ctx, parsed)
	if err != nil {
		return semantic.Join{}, mapNotFound(err)
	}
	return joinToDomain(row), nil
}

// ListJoins implements the corresponding port method.
func (r *SemanticRepo) ListJoins(ctx context.Context, dataSourceID string) ([]semantic.Join, error) {
	dsID, err := uuid.Parse(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListJoinsByDataSource(ctx, dsID)
	if err != nil {
		return nil, err
	}
	out := make([]semantic.Join, 0, len(rows))
	for _, row := range rows {
		out = append(out, joinToDomain(row))
	}
	return out, nil
}

// UpdateJoin implements the corresponding port method.
func (r *SemanticRepo) UpdateJoin(ctx context.Context, id string, j semantic.Join) (semantic.Join, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return semantic.Join{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateSemanticJoin(ctx, UpdateSemanticJoinParams{
		ID: parsed, Type: j.Type, Cardinality: j.Cardinality,
		FromColumn: j.FromColumn, ToColumn: j.ToColumn,
	})
	if err != nil {
		return semantic.Join{}, mapNotFound(err)
	}
	return joinToDomain(row), nil
}

// DeleteJoin implements the corresponding port method.
func (r *SemanticRepo) DeleteJoin(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteSemanticJoin(ctx, parsed)
}

// ---- versions -----------------------------------------------------------------

// Publish implements the corresponding port method.
func (r *SemanticRepo) Publish(ctx context.Context, v semantic.Version, payload []byte) (semantic.Version, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return semantic.Version{}, err
	}
	dsID, err := uuid.Parse(v.DataSourceID)
	if err != nil {
		return semantic.Version{}, err
	}
	var publishedBy pgtype.UUID
	if v.PublishedBy != "" {
		if parsed, perr := uuid.Parse(v.PublishedBy); perr == nil {
			publishedBy = pgtype.UUID{Bytes: parsed, Valid: true}
		}
	}
	row, err := r.q.CreateSemanticVersion(ctx, CreateSemanticVersionParams{
		ID: id, DataSourceID: dsID, Number: int32(v.Number),
		PublishedBy: publishedBy, PayloadHash: v.PayloadHash, Payload: payload,
	})
	if err != nil {
		return semantic.Version{}, err
	}
	out, err := versionToDomain(row)
	if err != nil {
		return semantic.Version{}, err
	}
	return out, nil
}

func versionToDomain(r SemanticVersion) (semantic.Version, error) {
	var payload map[string]any
	if err := json.Unmarshal(r.Payload, &payload); err != nil {
		return semantic.Version{}, err
	}
	_ = payload
	return semantic.Version{
		ID:           r.ID.String(),
		DataSourceID: r.DataSourceID.String(),
		Number:       int(r.Number),
		PublishedBy:  strPtr2(r.PublishedBy),
		PayloadHash:  r.PayloadHash,
		Payload:      r.Payload,
		PublishedAt:  r.PublishedAt,
	}, nil
}

func strPtr2(p pgtype.UUID) string {
	if !p.Valid {
		return ""
	}
	return uuid.UUID(p.Bytes).String()
}

// LatestVersion implements the corresponding port method.
func (r *SemanticRepo) LatestVersion(ctx context.Context, dataSourceID string) (semantic.Version, error) {
	dsID, err := uuid.Parse(dataSourceID)
	if err != nil {
		return semantic.Version{}, ports.ErrNotFound
	}
	row, err := r.q.LatestSemanticVersion(ctx, dsID)
	if err != nil {
		return semantic.Version{}, mapNotFound(err)
	}
	return versionToDomain(row)
}

// LoadVersion implements the corresponding port method.
func (r *SemanticRepo) LoadVersion(ctx context.Context, dataSourceID string, number int) ([]byte, error) {
	dsID, err := uuid.Parse(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	row, err := r.q.GetSemanticVersion(ctx, GetSemanticVersionParams{DataSourceID: dsID, Number: int32(number)})
	if err != nil {
		return nil, mapNotFound(err)
	}
	return row.Payload, nil
}
