// Package pgdriver implements the Postgres DataSourceDriver: connection
// testing with read-only safety warnings, catalog introspection, and the
// Phase 5 query execution path. Customer-DB pools are cached per config hash
// and share strict limits.
package pgdriver

import (
	"context"
	"crypto/tls"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/ports"
)

// Driver implements ports.DataSourceDriver and ports.Executor. Every
// connection passes the network policy guard before a pool is created.
type Driver struct {
	mu     sync.Mutex
	pools  map[string]cachedPool
	policy datasource.NetworkPolicy
	// now is swappable in tests.
	now func() time.Time
}

// cachedPool is a pool plus the moment its addresses were validated.
type cachedPool struct {
	pool      *pgxpool.Pool
	validated time.Time
}

// poolTTL bounds how long pinned addresses are reused. Pools dial the exact
// IPs that passed network validation; without a TTL a database that moves to
// a new address would stay unreachable until restart.
const poolTTL = 5 * time.Minute

// New builds the driver with the default (fail-closed) network policy.
func New() *Driver {
	return NewWithPolicy(datasource.DefaultNetworkPolicy())
}

// NewWithPolicy builds the driver with an explicit network policy.
func NewWithPolicy(policy datasource.NetworkPolicy) *Driver {
	return &Driver{pools: map[string]cachedPool{}, policy: policy, now: time.Now}
}

func configKey(cfg datasource.Config) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(cfg.DSN()))
	return fmt.Sprintf("%x", h.Sum64())
}

// pool returns a pool sized for analytics reads, dialing only the addresses
// that passed network validation.
func (d *Driver) pool(ctx context.Context, cfg datasource.Config) (*pgxpool.Pool, error) {
	// Resolve and classify the target before any dial, then dial the
	// validated addresses themselves: a DNS change between validation and
	// connect (rebinding) cannot redirect the connection.
	addresses, gerr := d.policy.ValidateConnection(cfg.Host, cfg.Port)
	if gerr != nil {
		return nil, fmt.Errorf("connection rejected by network policy: %w", gerr)
	}
	key := configKey(cfg)
	d.mu.Lock()
	defer d.mu.Unlock()
	if cached, ok := d.pools[key]; ok && d.now().Sub(cached.validated) < poolTTL {
		return cached.pool, nil
	}
	if stale, ok := d.pools[key]; ok {
		// Re-validate DNS: drop the previous pinned pool so it cannot linger.
		delete(d.pools, key)
		stale.pool.Close()
	}
	pinned := make([]string, 0, len(addresses))
	for _, ip := range addresses {
		pinned = append(pinned, ip.String())
	}
	parsed, err := pgxpool.ParseConfig(cfg.DSNForHosts(pinned))
	if err != nil {
		return nil, err
	}
	pinServerName(parsed.ConnConfig, cfg.Host)
	parsed.MaxConns = 8
	parsed.MinConns = 0
	parsed.MaxConnLifetime = time.Hour
	parsed.MaxConnIdleTime = 10 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, parsed)
	if err != nil {
		return nil, err
	}
	d.pools[key] = cachedPool{pool: pool, validated: d.now()}
	return pool, nil
}

// pinServerName restores the configured hostname for TLS. The connection
// dials validated IP addresses, but SNI and certificate verification must
// use the name the administrator entered, not the address.
func pinServerName(cfg *pgx.ConnConfig, host string) {
	rename := func(tc *tls.Config) *tls.Config {
		if tc == nil {
			return nil
		}
		cloned := tc.Clone()
		cloned.ServerName = host
		return cloned
	}
	cfg.TLSConfig = rename(cfg.TLSConfig)
	for i := range cfg.Fallbacks {
		cfg.Fallbacks[i].TLSConfig = rename(cfg.Fallbacks[i].TLSConfig)
	}
}

// CloseAll releases cached customer pools (shutdown/admin tests).
func (d *Driver) CloseAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, cached := range d.pools {
		cached.pool.Close()
		delete(d.pools, k)
	}
}

// Ping verifies connectivity and collects read-only safety warnings:
// a role able to create schemas/objects or with superuser/role privileges
// must not be used for analytics (defense in depth, spec §5.3a).
func (d *Driver) Ping(ctx context.Context, cfg datasource.Config) (ports.ConnectionTest, error) {
	start := time.Now()
	pool, err := d.pool(ctx, cfg)
	if err != nil {
		return ports.ConnectionTest{OK: false, Error: "config error: " + err.Error()}, nil
	}
	pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return ports.ConnectionTest{OK: false, Error: err.Error()}, nil
	}
	var version string
	if err := pool.QueryRow(pingCtx, "SHOW server_version").Scan(&version); err != nil {
		version = "unknown"
	}

	warnings, err := d.privilegeWarnings(pingCtx, pool)
	if err != nil {
		warnings = []string{"could not inspect role privileges: " + err.Error()}
	}

	return ports.ConnectionTest{
		OK:        true,
		LatencyMS: time.Since(start).Milliseconds(),
		Version:   version,
		Warnings:  warnings,
	}, nil
}

// privilegeWarnings checks catalog privileges of the connecting role.
func (d *Driver) privilegeWarnings(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	const q = `
SELECT
    (SELECT rolsuper OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname = current_user) AS is_powerful,
    has_database_privilege(current_user, current_database(), 'CREATE') AS db_create,
    COALESCE(bool_or(has_schema_privilege(current_user, n.nspname, 'CREATE')), false) AS any_schema_create
FROM pg_namespace n
WHERE n.nspname NOT IN ('pg_catalog', 'information_schema')
  AND has_schema_privilege(current_user, n.nspname, 'CREATE')
HAVING count(*) > 0 OR true
LIMIT 1;`
	var powerful, dbCreate, schemaCreate bool
	row := pool.QueryRow(ctx, q)
	if err := row.Scan(&powerful, &dbCreate, &schemaCreate); err != nil {
		// HAVING true keeps one row; a hard error means catalogs are restricted.
		return nil, err
	}
	var warnings []string
	if powerful {
		warnings = append(warnings, "role has superuser/role/database privileges — create a dedicated read-only role for Lumen")
	}
	if dbCreate || schemaCreate {
		warnings = append(warnings, "role can create objects (CREATE on database or a schema) — prefer a read-only role")
	}
	return warnings, nil
}

// Introspect reads user tables and views from the catalogs. System schemas
// (pg_%, information_schema) are excluded; extensions' data stays out.
func (d *Driver) Introspect(ctx context.Context, cfg datasource.Config) (datasource.SchemaDefinition, error) {
	pool, err := d.pool(ctx, cfg)
	if err != nil {
		return datasource.SchemaDefinition{}, err
	}
	def := datasource.SchemaDefinition{Tables: []datasource.TableDef{}}

	// Tables + views with row estimates and comments.
	const tablesQ = `
SELECT
    n.nspname AS schema,
    c.relname AS name,
    CASE WHEN c.relkind IN ('r','p') THEN 'table' ELSE 'view' END AS kind,
    obj_description(c.oid, 'pg_class') AS comment,
    COALESCE(c.reltuples::bigint, 0) AS row_estimate
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r','p','v','m')
  AND n.nspname NOT IN ('pg_catalog','information_schema')
  AND n.nspname NOT LIKE 'pg_%'
  AND n.nspname NOT LIKE 'pg_toast%'
ORDER BY n.nspname, c.relname;`

	type rowMeta struct {
		schema, name, kind string
		comment            *string
		rowEstimate        int64
	}
	rows, err := pool.Query(ctx, tablesQ)
	if err != nil {
		return def, err
	}
	var metas []rowMeta
	for rows.Next() {
		var m rowMeta
		if err := rows.Scan(&m.schema, &m.name, &m.kind, &m.comment, &m.rowEstimate); err != nil {
			rows.Close()
			return def, err
		}
		metas = append(metas, m)
	}
	rows.Close()

	for _, m := range metas {
		td := datasource.TableDef{
			Schema:      m.schema,
			Name:        m.name,
			Kind:        m.kind,
			Comment:     m.comment,
			RowEstimate: m.rowEstimate,
			Columns:     []datasource.ColumnDef{},
		}
		if err := d.loadColumns(ctx, pool, &td); err != nil {
			return def, err
		}
		if td.Kind == "table" {
			if err := d.loadPrimaryKey(ctx, pool, &td); err != nil {
				return def, err
			}
			if err := d.loadForeignKeys(ctx, pool, &td); err != nil {
				return def, err
			}
		}
		def.Tables = append(def.Tables, td)
	}
	slog.Debug("introspection complete", "tables", len(def.Tables))
	return def, nil
}

func (d *Driver) loadColumns(ctx context.Context, pool *pgxpool.Pool, td *datasource.TableDef) error {
	const q = `
SELECT a.attname,
       format_type(a.atttypid, a.atttypmod) AS data_type,
       NOT a.attnotnull AS is_nullable,
       pg_get_expr(ad.adbin, ad.adrelid) AS column_default
FROM pg_attribute a
LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
WHERE a.attrelid = $1::regclass
  AND a.attnum > 0
  AND NOT a.attisdropped
ORDER BY a.attnum;`
	rows, err := pool.Query(ctx, q, td.Schema+"."+td.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c datasource.ColumnDef
		if err := rows.Scan(&c.Name, &c.DataType, &c.IsNullable, &c.Default); err != nil {
			return err
		}
		td.Columns = append(td.Columns, c)
	}
	return rows.Err()
}

func (d *Driver) loadPrimaryKey(ctx context.Context, pool *pgxpool.Pool, td *datasource.TableDef) error {
	const q = `
SELECT a.attname
FROM pg_index i
JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
WHERE i.indrelid = $1::regclass AND i.indisprimary
ORDER BY array_position(i.indkey, a.attnum);`
	rows, err := pool.Query(ctx, q, td.Schema+"."+td.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return err
		}
		td.PrimaryKey = append(td.PrimaryKey, col)
	}
	return rows.Err()
}

func (d *Driver) loadForeignKeys(ctx context.Context, pool *pgxpool.Pool, td *datasource.TableDef) error {
	const q = `
WITH fk AS (
    SELECT con.conname AS name,
           con.confrelid AS target_oid,
           unnest(con.conkey) AS from_attnum,
           unnest(con.confkey) AS to_attnum,
           generate_series(1, array_length(con.conkey, 1)) AS ord
    FROM pg_constraint con
    WHERE con.conrelid = $1::regclass AND con.contype = 'f'
)
SELECT fk.name,
       a_from.attname AS from_column,
       tn.nspname AS to_schema,
       t.relname AS to_table,
       a_to.attname AS to_column
FROM fk
JOIN pg_attribute a_from ON a_from.attrelid = $1::regclass AND a_from.attnum = fk.from_attnum
JOIN pg_class t ON t.oid = fk.target_oid
JOIN pg_namespace tn ON tn.oid = t.relnamespace
JOIN pg_attribute a_to ON a_to.attrelid = fk.target_oid AND a_to.attnum = fk.to_attnum
ORDER BY fk.name, fk.ord;`
	rows, err := pool.Query(ctx, q, td.Schema+"."+td.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	byName := map[string]*datasource.ForeignKeyDef{}
	var order []string
	for rows.Next() {
		var name, fromCol, toSchema, toTable, toCol string
		if err := rows.Scan(&name, &fromCol, &toSchema, &toTable, &toCol); err != nil {
			return err
		}
		fk, ok := byName[name]
		if !ok {
			fk = &datasource.ForeignKeyDef{Name: name, ToSchema: toSchema, ToTable: toTable}
			byName[name] = fk
			order = append(order, name)
		}
		fk.FromColumns = append(fk.FromColumns, fromCol)
		fk.ToColumns = append(fk.ToColumns, toCol)
	}
	for _, name := range order {
		td.ForeignKeys = append(td.ForeignKeys, *byName[name])
	}
	return rows.Err()
}

var _ ports.DataSourceDriver = (*Driver)(nil)
