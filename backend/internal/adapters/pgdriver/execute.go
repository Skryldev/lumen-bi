package pgdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/ports"
)

// common OIDs → friendly names (full coverage unnecessary for UI hints).
var oidNames = map[uint32]string{
	16: "bool", 20: "int8", 21: "int2", 23: "int4", 25: "text",
	700: "float4", 701: "float8", 1043: "varchar", 1700: "numeric",
	1114: "timestamp", 1184: "timestamptz", 1082: "date", 1083: "time",
}

// Execute runs sql inside a READ ONLY transaction with statement/lock/idle
// timeouts and fetches at most limits.MaxRows+1 rows (the +1 detects
// truncation). Any write attempt fails at the connection level (spec §5.3b-d).
func (d *Driver) Execute(ctx context.Context, cfg ports.DBConfig, sql string, params []any, limits ports.ExecuteLimits) (ports.ResultSet, error) {
	dsCfg := datasource.Config{
		Host: cfg.Host, Port: cfg.Port, Database: cfg.Database,
		User: cfg.User, Password: cfg.Password, SSLMode: cfg.SSLMode,
	}
	pool, err := d.pool(ctx, dsCfg)
	if err != nil {
		return ports.ResultSet{}, err
	}

	start := time.Now()
	tx, err := beginGuarded(ctx, pool, limits)
	if err != nil {
		return ports.ResultSet{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	fetchLimit := limits.MaxRows + 1 // +1 to detect truncation
	rows, err := tx.Query(ctx, sql, params...)
	if err != nil {
		return ports.ResultSet{}, mapQueryError(err)
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()
	result := ports.ResultSet{Columns: make([]ports.Column, 0, len(fields))}
	for _, fd := range fields {
		result.Columns = append(result.Columns, ports.Column{Name: fd.Name, Type: oidName(fd.DataTypeOID)})
	}

	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return ports.ResultSet{}, fmt.Errorf("scan row: %w", err)
		}
		if len(result.Rows) >= fetchLimit {
			result.Truncated = true
			break
		}
		result.Rows = append(result.Rows, values)
	}
	if err := rows.Err(); err != nil {
		return ports.ResultSet{}, mapQueryError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ports.ResultSet{}, mapQueryError(err)
	}

	result.RowCount = len(result.Rows)
	result.DurationMS = time.Since(start).Milliseconds()
	return result, nil
}

// beginGuarded opens a READ ONLY transaction with the session guardrails:
// statement, lock and idle-in-transaction timeouts. Every statement the
// executor runs goes through here.
func beginGuarded(ctx context.Context, pool *pgxpool.Pool, limits ports.ExecuteLimits) (pgx.Tx, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin read-only tx: %w", err)
	}
	for _, stmt := range []string{
		fmt.Sprintf("SET LOCAL statement_timeout = %d", limits.StatementTimeout.Milliseconds()),
		fmt.Sprintf("SET LOCAL lock_timeout = %d", limits.LockTimeout.Milliseconds()),
		fmt.Sprintf("SET LOCAL idle_in_transaction_session_timeout = %d", limits.IdleTxTimeout.Milliseconds()),
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			_ = tx.Rollback(ctx)
			return nil, fmt.Errorf("apply %s: %w", stmt, err)
		}
	}
	return tx, nil
}

// explainPlanNode is one node of PostgreSQL's EXPLAIN (FORMAT JSON) output.
type explainPlanNode struct {
	NodeType     string            `json:"Node Type"`
	RelationName string            `json:"Relation Name"`
	IndexName    string            `json:"Index Name"`
	TotalCost    float64           `json:"Total Cost"`
	PlanRows     float64           `json:"Plan Rows"`
	Plans        []json.RawMessage `json:"Plans"`
}

// Explain plans a statement in a READ ONLY transaction and returns the cost
// estimate. The statement is never executed: EXPLAIN runs without ANALYZE.
func (d *Driver) Explain(ctx context.Context, cfg ports.DBConfig, sql string, params []any, limits ports.ExecuteLimits) (ports.ExplainResult, error) {
	pool, err := d.pool(ctx, datasource.Config{
		Host: cfg.Host, Port: cfg.Port, Database: cfg.Database,
		User: cfg.User, Password: cfg.Password, SSLMode: cfg.SSLMode,
	})
	if err != nil {
		return ports.ExplainResult{}, err
	}
	tx, err := beginGuarded(ctx, pool, limits)
	if err != nil {
		return ports.ExplainResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, "EXPLAIN (FORMAT JSON) "+sql, params...)
	if err != nil {
		return ports.ExplainResult{}, mapQueryError(err)
	}
	defer rows.Close()
	if !rows.Next() {
		return ports.ExplainResult{}, fmt.Errorf("explain returned no plan")
	}
	var raw []byte
	if err := rows.Scan(&raw); err != nil {
		return ports.ExplainResult{}, fmt.Errorf("read plan: %w", err)
	}
	// The rows must be closed before the transaction ends: the connection
	// is busy until they are.
	rows.Close()
	if err := rows.Err(); err != nil {
		return ports.ExplainResult{}, mapQueryError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ports.ExplainResult{}, mapQueryError(err)
	}

	var doc []struct {
		Plan         json.RawMessage `json:"Plan"`
		PlanningTime float64         `json:"Planning Time"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc) > 1 {
		return ports.ExplainResult{}, fmt.Errorf("parse plan: %w", err)
	}
	if len(doc) == 0 {
		return ports.ExplainResult{}, fmt.Errorf("explain returned no plan")
	}
	out := ports.ExplainResult{PlanningMS: doc[0].PlanningTime, Nodes: []ports.ExplainNode{}}
	collectExplainNodes(doc[0].Plan, 0, &out.Nodes)
	return out, nil
}

// collectExplainNodes flattens the plan tree in depth-first order.
func collectExplainNodes(raw json.RawMessage, depth int, out *[]ports.ExplainNode) {
	var node explainPlanNode
	if err := json.Unmarshal(raw, &node); err != nil {
		return
	}
	*out = append(*out, ports.ExplainNode{
		Depth: depth, Node: node.NodeType, Relation: node.RelationName, Index: node.IndexName,
		TotalCost: node.TotalCost, Rows: node.PlanRows,
	})
	for _, child := range node.Plans {
		collectExplainNodes(child, depth+1, out)
	}
}

// mapQueryError translates driver errors into user-safe messages (timeouts,
// permission denials) without leaking SQL or internals.
func mapQueryError(err error) error {
	msg := err.Error()
	switch {
	case containsAny(msg, "statement_timeout", "canceling statement due to statement timeout"):
		return fmt.Errorf("query timed out — narrow the filters or reduce the range")
	case containsAny(msg, "permission denied", "read-only transaction"):
		return fmt.Errorf("query rejected: the data source role is read-only or lacks permission")
	case containsAny(msg, "does not exist"):
		return fmt.Errorf("query rejected: referenced object does not exist")
	default:
		return fmt.Errorf("query execution failed")
	}
}

func oidName(oid uint32) string {
	if name, ok := oidNames[oid]; ok {
		return name
	}
	return fmt.Sprintf("oid:%d", oid)
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if containsStr(s, n) {
			return true
		}
	}
	return false
}

func containsStr(s, sub string) bool {
	return strings.Contains(s, sub)
}
