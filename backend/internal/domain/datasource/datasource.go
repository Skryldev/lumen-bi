// Package datasource holds data-source entities, connection config and the
// discovered schema model shared by the driver, service and semantic layer.
package datasource

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Kind is the (currently single) supported driver kind.
type Kind string

// KindPostgres is the only implemented driver.
const KindPostgres Kind = "postgres"

// Status of the stored connection.
type Status string

// Connection lifecycle statuses.
const (
	StatusUntested Status = "untested"
	StatusOK       Status = "ok"
	StatusError    Status = "error"
)

// Config is the full connection config (contains the password; never leaves
// the app layer unencrypted).
type Config struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
	SSLMode  string `json:"ssl_mode"`
}

// Masked is the API-facing projection (no password ever).
type Masked struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	SSLMode  string `json:"ssl_mode,omitempty"`
}

// Masked strips the password for API responses.
func (c Config) Masked() Masked {
	return Masked{Host: c.Host, Port: c.Port, Database: c.Database, User: c.User, SSLMode: c.SSLMode}
}

// DSN builds a libpq keyword/value connection string for the configured
// host.
func (c Config) DSN() string {
	return c.DSNForHosts([]string{c.Host})
}

// DSNForHosts builds a libpq keyword/value connection string for an explicit
// host list. The driver uses it to pin the addresses a hostname resolved to
// during network validation, so the dial cannot be redirected by a later
// DNS change. Every value is quoted per libpq rules, so credentials
// containing spaces, quotes, backslashes or delimiters cannot break the
// string or inject another keyword.
func (c Config) DSNForHosts(hosts []string) string {
	ssl := c.SSLMode
	if ssl == "" {
		ssl = "prefer"
	}
	port := c.Port
	if port == 0 {
		port = 5432
	}
	return strings.Join([]string{
		"host=" + kvValue(strings.Join(hosts, ",")),
		"port=" + strconv.Itoa(port),
		"user=" + kvValue(c.User),
		"password=" + kvValue(c.Password),
		"dbname=" + kvValue(c.Database),
		"sslmode=" + kvValue(ssl),
	}, " ")
}

// kvValue quotes a libpq keyword/value argument. libpq requires single
// quotes around an empty value or one containing whitespace, a single
// quote or a backslash; inside quotes, quotes and backslashes are escaped
// with a backslash.
func kvValue(v string) string {
	if v == "" {
		return "''"
	}
	if !strings.ContainsAny(v, " \t\r\n'\\") {
		return v
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'"
}

// DataSource is the stored entity.
type DataSource struct {
	ID                 string
	Name               string
	Kind               Kind
	CreatedBy          string
	Config             Config // decrypted on load; never serialized to API
	Status             Status
	LastError          string
	LastIntrospectedAt *time.Time
	CreatedAt          time.Time
}

// Redacted is the projection for roles that may only view the data catalog
// (ADR-0013): identity and health status, with every connection detail
// removed, along with the last error, which can embed host names or
// credentials, and the creating user.
func (d DataSource) Redacted() DataSource {
	out := d
	out.Config = Config{}
	out.LastError = ""
	out.CreatedBy = ""
	return out
}

// Masked is the API projection.
func (d DataSource) Masked() map[string]any {
	return map[string]any{
		"id":                   d.ID,
		"name":                 d.Name,
		"kind":                 string(d.Kind),
		"config":               d.Config.Masked(),
		"status":               string(d.Status),
		"last_error":           nilIfEmpty(d.LastError),
		"last_introspected_at": timePtr(d.LastIntrospectedAt),
		"created_at":           d.CreatedAt,
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func timePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// ColumnDef is one discovered column.
type ColumnDef struct {
	Name       string  `json:"name"`
	DataType   string  `json:"data_type"`
	IsNullable bool    `json:"is_nullable"`
	Default    *string `json:"column_default,omitempty"`
}

// ForeignKeyDef is one discovered FK.
type ForeignKeyDef struct {
	Name        string   `json:"name,omitempty"`
	FromColumns []string `json:"from_columns"`
	ToSchema    string   `json:"to_schema"`
	ToTable     string   `json:"to_table"`
	ToColumns   []string `json:"to_columns"`
}

// TableDef is one discovered table or view.
type TableDef struct {
	Schema      string          `json:"schema"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"` // "table" | "view"
	Comment     *string         `json:"comment,omitempty"`
	RowEstimate int64           `json:"row_estimate"`
	PrimaryKey  []string        `json:"primary_key,omitempty"`
	Columns     []ColumnDef     `json:"columns"`
	ForeignKeys []ForeignKeyDef `json:"foreign_keys,omitempty"`
}

// SchemaDefinition is the full introspected schema.
type SchemaDefinition struct {
	Tables []TableDef `json:"tables"`
}

// Hash returns a deterministic content hash for change detection.
func (s SchemaDefinition) Hash() string {
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// SchemaSnapshot is a stored introspection result.
type SchemaSnapshot struct {
	ID           string
	DataSourceID string
	Hash         string
	Schema       SchemaDefinition
	CapturedAt   time.Time
}

// Diff is the structured change-set between two schema snapshots.
type Diff struct {
	AddedTables    []string     `json:"added_tables"`
	RemovedTables  []string     `json:"removed_tables"`
	AddedColumns   []string     `json:"added_columns"`
	RemovedColumns []string     `json:"removed_columns"`
	TypeChanges    []TypeChange `json:"type_changes"`
}

// TypeChange is one column whose type changed.
type TypeChange struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// ComputeDiff compares two schemas by qualified table/column identity.
func ComputeDiff(prev, next SchemaDefinition) Diff {
	prevTables := map[string]TableDef{}
	for _, t := range prev.Tables {
		prevTables[t.Schema+"."+t.Name] = t
	}
	nextTables := map[string]TableDef{}
	for _, t := range next.Tables {
		nextTables[t.Schema+"."+t.Name] = t
	}

	out := Diff{
		AddedTables:    []string{},
		RemovedTables:  []string{},
		AddedColumns:   []string{},
		RemovedColumns: []string{},
		TypeChanges:    []TypeChange{},
	}

	for key, nt := range nextTables {
		pt, ok := prevTables[key]
		if !ok {
			out.AddedTables = append(out.AddedTables, key)
			continue
		}
		prevCols := map[string]ColumnDef{}
		for _, c := range pt.Columns {
			prevCols[c.Name] = c
		}
		nextCols := map[string]ColumnDef{}
		for _, c := range nt.Columns {
			nextCols[c.Name] = c
		}
		for name := range nextCols {
			if _, ok := prevCols[name]; !ok {
				out.AddedColumns = append(out.AddedColumns, key+"."+name)
			}
		}
		for name, pc := range prevCols {
			nc, ok := nextCols[name]
			if !ok {
				out.RemovedColumns = append(out.RemovedColumns, key+"."+name)
				continue
			}
			if pc.DataType != nc.DataType {
				out.TypeChanges = append(out.TypeChanges, TypeChange{
					Table: key, Column: name, From: pc.DataType, To: nc.DataType,
				})
			}
		}
	}
	for key := range prevTables {
		if _, ok := nextTables[key]; !ok {
			out.RemovedTables = append(out.RemovedTables, key)
		}
	}
	return out
}
