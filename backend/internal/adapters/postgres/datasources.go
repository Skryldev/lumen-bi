package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/ports"
)

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func snapshotToDomain(row SchemaSnapshot) (datasource.SchemaSnapshot, error) {
	var def datasource.SchemaDefinition
	if err := json.Unmarshal(row.Schema, &def); err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	return datasource.SchemaSnapshot{
		ID:           row.ID.String(),
		DataSourceID: row.DatasourceID.String(),
		Hash:         row.Hash,
		Schema:       def,
		CapturedAt:   row.CapturedAt,
	}, nil
}

// DataSourceRepo implements ports.DataSourceRepo.
type DataSourceRepo struct {
	q *Queries
}

var _ ports.DataSourceRepo = (*DataSourceRepo)(nil)

func dsToDomain(row DataSource) datasource.DataSource {
	return datasource.DataSource{
		ID:                 row.ID.String(),
		Name:               row.Name,
		Kind:               datasource.Kind(row.Kind),
		Status:             datasource.Status(row.Status),
		LastError:          strPtr(row.LastError),
		LastIntrospectedAt: timePtr(row.LastIntrospectedAt),
		CreatedAt:          row.CreatedAt,
	}
}

// NewDataSourceRepo exposes the datasource repository.
func NewDataSourceRepo(db DBTX) *DataSourceRepo {
	return &DataSourceRepo{q: New(db)}
}

// Create implements the corresponding port method.
func (r *DataSourceRepo) Create(ctx context.Context, d datasource.DataSource, configEncrypted string) (datasource.DataSource, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return datasource.DataSource{}, err
	}
	var createdBy pgtype.UUID
	if parsed, perr := uuid.Parse(d.CreatedBy); perr == nil {
		createdBy = pgtype.UUID{Bytes: parsed, Valid: true}
	}
	row, err := r.q.CreateDataSource(ctx, CreateDataSourceParams{
		ID:              id,
		Name:            d.Name,
		Kind:            string(d.Kind),
		ConfigEncrypted: configEncrypted,
		Status:          string(datasource.StatusUntested),
		CreatedBy:       createdBy,
	})
	if err != nil {
		return datasource.DataSource{}, err
	}
	return dsToDomain(row), nil
}

// GetByID implements the corresponding port method.
func (r *DataSourceRepo) GetByID(ctx context.Context, id string) (datasource.DataSource, string, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return datasource.DataSource{}, "", ports.ErrNotFound
	}
	row, err := r.q.GetDataSource(ctx, parsed)
	if err != nil {
		return datasource.DataSource{}, "", mapNotFound(err)
	}
	return dsToDomain(row), row.ConfigEncrypted, nil
}

// List implements the corresponding port method.
func (r *DataSourceRepo) List(ctx context.Context, limit, offset int) ([]datasource.DataSource, error) {
	rows, err := r.q.ListDataSources(ctx, ListDataSourcesParams{Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, err
	}
	out := make([]datasource.DataSource, 0, len(rows))
	for _, row := range rows {
		out = append(out, dsToDomain(row))
	}
	return out, nil
}

// Count implements the corresponding port method.
func (r *DataSourceRepo) Count(ctx context.Context) (int64, error) {
	return r.q.CountDataSources(ctx)
}

// UpdateName implements the corresponding port method.
func (r *DataSourceRepo) UpdateName(ctx context.Context, id, name string) (datasource.DataSource, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return datasource.DataSource{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateDataSourceName(ctx, UpdateDataSourceNameParams{ID: parsed, Name: name})
	if err != nil {
		return datasource.DataSource{}, mapNotFound(err)
	}
	return dsToDomain(row), nil
}

// UpdateConfig implements the corresponding port method.
func (r *DataSourceRepo) UpdateConfig(ctx context.Context, id, configEncrypted string) (datasource.DataSource, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return datasource.DataSource{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateDataSourceConfig(ctx, UpdateDataSourceConfigParams{ID: parsed, ConfigEncrypted: configEncrypted})
	if err != nil {
		return datasource.DataSource{}, mapNotFound(err)
	}
	return dsToDomain(row), nil
}

// UpdateStatus implements the corresponding port method.
func (r *DataSourceRepo) UpdateStatus(ctx context.Context, id string, status datasource.Status, lastError string) (datasource.DataSource, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return datasource.DataSource{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateDataSourceStatus(ctx, UpdateDataSourceStatusParams{ID: parsed, Status: string(status), LastError: ptrStr(lastError)})
	if err != nil {
		return datasource.DataSource{}, mapNotFound(err)
	}
	return dsToDomain(row), nil
}

// TouchIntrospected implements the corresponding port method.
func (r *DataSourceRepo) TouchIntrospected(ctx context.Context, id string, at time.Time) (datasource.DataSource, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return datasource.DataSource{}, ports.ErrNotFound
	}
	row, err := r.q.TouchDataSourceIntrospected(ctx, parsed)
	if err != nil {
		return datasource.DataSource{}, mapNotFound(err)
	}
	return dsToDomain(row), nil
}

// Delete implements the corresponding port method.
func (r *DataSourceRepo) Delete(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteDataSource(ctx, parsed)
}

// CreateSnapshot implements the corresponding port method.
func (r *DataSourceRepo) CreateSnapshot(ctx context.Context, s datasource.SchemaSnapshot) (datasource.SchemaSnapshot, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	dsID, err := uuid.Parse(s.DataSourceID)
	if err != nil {
		return datasource.SchemaSnapshot{}, ports.ErrNotFound
	}
	schemaJSON, err := jsonMarshal(s.Schema)
	if err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	row, err := r.q.CreateSchemaSnapshot(ctx, CreateSchemaSnapshotParams{
		ID:           id,
		DatasourceID: dsID,
		Hash:         s.Hash,
		Schema:       schemaJSON,
	})
	if err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	out, err := snapshotToDomain(row)
	if err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	return out, nil
}

// LatestSnapshot implements the corresponding port method.
func (r *DataSourceRepo) LatestSnapshot(ctx context.Context, datasourceID string) (datasource.SchemaSnapshot, error) {
	parsed, err := uuid.Parse(datasourceID)
	if err != nil {
		return datasource.SchemaSnapshot{}, ports.ErrNotFound
	}
	row, err := r.q.LatestSchemaSnapshot(ctx, parsed)
	if err != nil {
		return datasource.SchemaSnapshot{}, mapNotFound(err)
	}
	return snapshotToDomain(row)
}
