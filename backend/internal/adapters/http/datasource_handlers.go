package http

import (
	"context"
	"time"

	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/domain/user"
)

// toAPIDataSource masks credentials: the password never leaves the service.
func toAPIDataSource(d datasource.DataSource) DataSource {
	var sslMode *string
	if d.Config.SSLMode != "" {
		m := d.Config.SSLMode
		sslMode = &m
	}
	var lastErr *string
	if d.LastError != "" {
		lastErr = &d.LastError
	}
	var lastIntro *time.Time
	if d.LastIntrospectedAt != nil {
		lastIntro = d.LastIntrospectedAt
	}
	return DataSource{
		Id:   openapiUUID(d.ID),
		Name: d.Name,
		Kind: DataSourceKind(d.Kind),
		Config: struct {
			Database string  `json:"database"`
			Host     string  `json:"host"`
			Port     int     `json:"port"`
			SslMode  *string `json:"ssl_mode,omitempty"`
			User     string  `json:"user"`
		}{
			Database: d.Config.Database,
			Host:     d.Config.Host,
			Port:     d.Config.Port,
			// Password intentionally omitted (writeOnly in the spec).
			SslMode: sslMode,
			User:    d.Config.User,
		},
		Status:             DataSourceStatus(d.Status),
		LastError:          lastErr,
		LastIntrospectedAt: lastIntro,
		CreatedAt:          d.CreatedAt,
	}
}

func toAPISnapshot(s datasource.SchemaSnapshot) SchemaSnapshot {
	tables := make([]TableDef, 0, len(s.Schema.Tables))
	for _, t := range s.Schema.Tables {
		cols := make([]ColumnDef, 0, len(t.Columns))
		for _, c := range t.Columns {
			cols = append(cols, ColumnDef{
				Name:          c.Name,
				DataType:      c.DataType,
				IsNullable:    c.IsNullable,
				ColumnDefault: c.Default,
			})
		}
		pk := t.PrimaryKey
		if pk == nil {
			pk = []string{}
		}
		fks := make([]ForeignKeyDef, 0, len(t.ForeignKeys))
		for _, fk := range t.ForeignKeys {
			fkName := fk.Name
			fks = append(fks, ForeignKeyDef{
				Name:        &fkName,
				FromColumns: fk.FromColumns,
				ToSchema:    fk.ToSchema,
				ToTable:     fk.ToTable,
				ToColumns:   fk.ToColumns,
			})
		}
		var fksPtr *[]ForeignKeyDef
		if len(fks) > 0 {
			fksPtr = &fks
		}
		var pkPtr *[]string
		if len(pk) > 0 {
			pkPtr = &pk
		}
		rowEstimate := int(t.RowEstimate)
		tables = append(tables, TableDef{
			Schema:      t.Schema,
			Name:        t.Name,
			Kind:        TableDefKind(t.Kind),
			Comment:     t.Comment,
			RowEstimate: &rowEstimate,
			PrimaryKey:  pkPtr,
			Columns:     cols,
			ForeignKeys: fksPtr,
		})
	}
	return SchemaSnapshot{
		Id:           openapiUUID(s.ID),
		DatasourceId: openapiUUID(s.DataSourceID),
		Hash:         s.Hash,
		CapturedAt:   s.CapturedAt,
		Schema: &SchemaDefinition{
			Tables: tables,
		},
	}
}

func toAPIDiff(d datasource.Diff) SnapshotDiff {
	changes := make([]struct {
		Column string `json:"column"`
		From   string `json:"from"`
		Table  string `json:"table"`
		To     string `json:"to"`
	}, 0, len(d.TypeChanges))
	for _, tc := range d.TypeChanges {
		changes = append(changes, struct {
			Column string `json:"column"`
			From   string `json:"from"`
			Table  string `json:"table"`
			To     string `json:"to"`
		}{Column: tc.Column, From: tc.From, Table: tc.Table, To: tc.To})
	}
	return SnapshotDiff{
		AddedTables:    d.AddedTables,
		RemovedTables:  d.RemovedTables,
		AddedColumns:   d.AddedColumns,
		RemovedColumns: d.RemovedColumns,
		TypeChanges:    changes,
	}
}

func actorSafe(ctx context.Context) user.SafeUser {
	a, _ := ActorFromCtx(ctx)
	email := actorEmailFromCtx(ctx)
	return user.SafeUser{ID: a.ID, Email: email, Role: a.Role}
}

func derefSSL(m *DataSourceConfigSslMode) string {
	if m == nil {
		return "prefer"
	}
	return string(*m)
}

func derefPassword(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---- handlers -----------------------------------------------------------------

// ListDataSources implements the generated strict interface.
func (s *Server) ListDataSources(ctx context.Context, request ListDataSourcesRequestObject) (ListDataSourcesResponseObject, error) {
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	list, err := s.svc.DataSources.List(ctx, actorSafe(ctx), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]DataSource, 0, len(list.Items))
	for _, d := range list.Items {
		items = append(items, toAPIDataSource(d))
	}
	return ListDataSources200JSONResponse(DataSourceList{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    int(list.Total),
	}), nil
}

// CreateDataSource implements the generated strict interface.
func (s *Server) CreateDataSource(ctx context.Context, request CreateDataSourceRequestObject) (CreateDataSourceResponseObject, error) {
	cfg := datasource.Config{
		Host:     request.Body.Config.Host,
		Port:     request.Body.Config.Port,
		Database: request.Body.Config.Database,
		User:     request.Body.Config.User,
		Password: derefPassword(request.Body.Config.Password),
		SSLMode:  derefSSL(request.Body.Config.SslMode),
	}
	created, err := s.svc.DataSources.Create(ctx, actorSafe(ctx), request.Body.Name, cfg, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	return CreateDataSource201JSONResponse(toAPIDataSource(created)), nil
}

// TestDataSourceConnection implements the generated strict interface.
func (s *Server) TestDataSourceConnection(ctx context.Context, request TestDataSourceConnectionRequestObject) (TestDataSourceConnectionResponseObject, error) {
	cfg := datasource.Config{
		Host:     request.Body.Host,
		Port:     request.Body.Port,
		Database: request.Body.Database,
		User:     request.Body.User,
		Password: derefPassword(request.Body.Password),
		SSLMode:  derefSSL(request.Body.SslMode),
	}
	result, err := s.svc.DataSources.Test(ctx, actorSafe(ctx), cfg, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	warnings := result.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	errMsg := ""
	if result.Error != "" {
		errMsg = result.Error
	}
	latency := int(result.LatencyMS)
	return TestDataSourceConnection200JSONResponse(ConnectionTestResult{
		Ok:        result.OK,
		LatencyMs: &latency,
		Version:   &result.Version,
		Error:     &errMsg,
		Warnings:  &warnings,
	}), nil
}

// GetDataSource implements the generated strict interface.
func (s *Server) GetDataSource(ctx context.Context, request GetDataSourceRequestObject) (GetDataSourceResponseObject, error) {
	d, err := s.svc.DataSources.Get(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	return GetDataSource200JSONResponse(toAPIDataSource(d)), nil
}

// UpdateDataSource implements the generated strict interface.
func (s *Server) UpdateDataSource(ctx context.Context, request UpdateDataSourceRequestObject) (UpdateDataSourceResponseObject, error) {
	var name *string
	var cfg *datasource.Config
	if request.Body.Name != nil {
		name = request.Body.Name
	}
	if request.Body.Config != nil {
		cfg = &datasource.Config{
			Host:     request.Body.Config.Host,
			Port:     request.Body.Config.Port,
			Database: request.Body.Config.Database,
			User:     request.Body.Config.User,
			Password: derefPassword(request.Body.Config.Password),
			SSLMode:  derefSSL(request.Body.Config.SslMode),
		}
	}
	updated, err := s.svc.DataSources.Update(ctx, actorSafe(ctx), request.Id.String(), name, cfg, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	if cfg != nil {
		s.svc.Query.InvalidateAll(ctx) // credentials/target changed
	}
	return UpdateDataSource200JSONResponse(toAPIDataSource(updated)), nil
}

// DeleteDataSource implements the generated strict interface.
func (s *Server) DeleteDataSource(ctx context.Context, request DeleteDataSourceRequestObject) (DeleteDataSourceResponseObject, error) {
	if err := s.svc.DataSources.Delete(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	s.svc.Query.InvalidateAll(ctx)
	return DeleteDataSource204Response{}, nil
}

// IntrospectDataSource implements the generated strict interface.
func (s *Server) IntrospectDataSource(ctx context.Context, request IntrospectDataSourceRequestObject) (IntrospectDataSourceResponseObject, error) {
	result, err := s.svc.DataSources.Introspect(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	return IntrospectDataSource200JSONResponse(IntrospectionResult{
		Snapshot: toAPISnapshot(result.Snapshot),
		Diff:     toAPIDiff(result.Diff),
		Warnings: nil,
	}), nil
}

// GetDataSourceSnapshot implements the generated strict interface.
func (s *Server) GetDataSourceSnapshot(ctx context.Context, request GetDataSourceSnapshotRequestObject) (GetDataSourceSnapshotResponseObject, error) {
	snapshot, err := s.svc.DataSources.LatestSnapshot(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	return GetDataSourceSnapshot200JSONResponse(toAPISnapshot(snapshot)), nil
}
