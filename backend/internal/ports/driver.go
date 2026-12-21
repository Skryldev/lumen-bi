package ports

import (
	"context"
	"time"

	"github.com/lumenbi/backend/internal/domain/datasource"
)

// ConnectionTest reports reachability and safety warnings for a config.
type ConnectionTest struct {
	OK        bool
	LatencyMS int64
	Version   string
	Error     string
	Warnings  []string
}

// DataSourceDriver abstracts a customer-DB engine. Only Postgres is
// implemented; the SQL compiler (Phase 5) targets Dialect, never raw strings.
type DataSourceDriver interface {
	// Ping verifies connectivity; returns latency, server version, warnings.
	Ping(ctx context.Context, cfg datasource.Config) (ConnectionTest, error)
	// Introspect reads tables, views, columns, PK/FK, row estimates, comments.
	Introspect(ctx context.Context, cfg datasource.Config) (datasource.SchemaDefinition, error)
}

// DataSourceRepo persists data sources and schema snapshots.
type DataSourceRepo interface {
	Create(ctx context.Context, d datasource.DataSource, configEncrypted string) (datasource.DataSource, error)
	GetByID(ctx context.Context, id string) (datasource.DataSource, string, error) // entity + encrypted config
	List(ctx context.Context, limit, offset int) ([]datasource.DataSource, error)
	Count(ctx context.Context) (int64, error)
	UpdateName(ctx context.Context, id, name string) (datasource.DataSource, error)
	UpdateConfig(ctx context.Context, id, configEncrypted string) (datasource.DataSource, error)
	UpdateStatus(ctx context.Context, id string, status datasource.Status, lastError string) (datasource.DataSource, error)
	TouchIntrospected(ctx context.Context, id string, at time.Time) (datasource.DataSource, error)
	Delete(ctx context.Context, id string) error

	CreateSnapshot(ctx context.Context, s datasource.SchemaSnapshot) (datasource.SchemaSnapshot, error)
	LatestSnapshot(ctx context.Context, datasourceID string) (datasource.SchemaSnapshot, error)
}
