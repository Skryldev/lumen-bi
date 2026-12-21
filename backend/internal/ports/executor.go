package ports

import (
	"context"
	"time"
)

// Column is one result column with its type for UI hints.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ResultSet is a materialized query result.
type ResultSet struct {
	Columns    []Column `json:"columns"`
	Rows       [][]any  `json:"rows"`
	RowCount   int      `json:"row_count"`
	Truncated  bool     `json:"truncated"`
	DurationMS int64    `json:"duration_ms"`
}

// ExecuteLimits are the defense-in-depth constraints applied to every
// customer-DB query run (spec §5.3).
type ExecuteLimits struct {
	StatementTimeout time.Duration
	LockTimeout      time.Duration
	IdleTxTimeout    time.Duration
	MaxRows          int
}

// DefaultExecuteLimits matches the security model defaults.
func DefaultExecuteLimits() ExecuteLimits {
	return ExecuteLimits{
		StatementTimeout: 30 * time.Second,
		LockTimeout:      2 * time.Second,
		IdleTxTimeout:    15 * time.Second,
		MaxRows:          10000,
	}
}

// DBConfig is the decrypted connection target for an Execute call.
type DBConfig struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	SSLMode  string
}

// ExplainNode is one node of the database's plan for a statement.
type ExplainNode struct {
	Depth     int     `json:"depth"`
	Node      string  `json:"node"`               // "Seq Scan", "Hash Join"…
	Relation  string  `json:"relation,omitempty"` // the table, when the node scans one
	Index     string  `json:"index,omitempty"`
	TotalCost float64 `json:"total_cost"`
	Rows      float64 `json:"rows"`
}

// ExplainResult is the cost estimate of a statement. It comes from EXPLAIN
// without ANALYZE: the statement is planned, never executed.
type ExplainResult struct {
	PlanningMS float64       `json:"planning_ms"`
	Nodes      []ExplainNode `json:"nodes"`
}

// Executor runs compiled queries against a customer database inside
// BEGIN READ ONLY transactions with statement/lock timeouts and a hard row
// cap. Implementations must never run statements outside those constraints.
type Executor interface {
	Execute(ctx context.Context, cfg DBConfig, sql string, params []any, limits ExecuteLimits) (ResultSet, error)
	Explain(ctx context.Context, cfg DBConfig, sql string, params []any, limits ExecuteLimits) (ExplainResult, error)
}
