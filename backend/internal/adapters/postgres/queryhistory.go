package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lumenbi/backend/internal/ports"
)

// QueryHistoryRepo stores structured execution records (V2 §10.9). Like the
// audit repository it is append-only for readers: the platform never edits
// or deletes individual records (a retention policy, when it lands, is a
// bulk operation).
type QueryHistoryRepo struct{ db DBTX }

// NewQueryHistoryRepo wires the history repository over the metadata pool.
func NewQueryHistoryRepo(db DBTX) *QueryHistoryRepo { return &QueryHistoryRepo{db: db} }

// Insert records one execution outcome.
func (r *QueryHistoryRepo) Insert(ctx context.Context, e ports.QueryHistoryEntry) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO query_history
			(id, user_id, user_email, data_source_id, data_source_name,
			 model_name, spec_hash, status, duration_ms, rows, cached,
			 policy_version, created_at)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		e.ID, e.UserID, e.UserEmail, e.DataSourceID, e.DataSourceName,
		e.ModelName, e.SpecHash, e.Status, e.DurationMS, e.Rows, e.Cached,
		e.PolicyVersion, e.CreatedAt)
	return err
}

// List returns one page of history, newest first. The filter's user scope
// is enforced by the caller (the app service); the repository only filters.
func (r *QueryHistoryRepo) List(ctx context.Context, f ports.QueryHistoryFilter) (ports.QueryHistoryPage, error) {
	where := []string{"true"}
	args := []any{}
	if f.UserID != nil && *f.UserID != "" {
		args = append(args, *f.UserID)
		where = append(where, fmt.Sprintf("user_id = $%d", len(args)))
	}
	if f.Status != nil && *f.Status != "" {
		args = append(args, *f.Status+"%")
		where = append(where, fmt.Sprintf("status LIKE $%d", len(args)))
	}
	clause := strings.Join(where, " AND ")

	var total int
	if err := r.db.QueryRow(ctx,
		`SELECT count(*) FROM query_history WHERE `+clause, args...).Scan(&total); err != nil {
		return ports.QueryHistoryPage{}, err
	}

	args = append(args, f.Limit, f.Offset)
	rows, err := r.db.Query(ctx, `
		SELECT id, COALESCE(user_id::text, ''), user_email,
		       data_source_id::text, data_source_name, model_name,
		       spec_hash, status, duration_ms, rows, cached,
		       policy_version, created_at
		FROM query_history WHERE `+clause+`
		ORDER BY created_at DESC
		LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return ports.QueryHistoryPage{}, err
	}
	defer rows.Close()

	page := ports.QueryHistoryPage{Total: total, Items: []ports.QueryHistoryEntry{}}
	for rows.Next() {
		var e ports.QueryHistoryEntry
		if err := rows.Scan(&e.ID, &e.UserID, &e.UserEmail, &e.DataSourceID,
			&e.DataSourceName, &e.ModelName, &e.SpecHash, &e.Status,
			&e.DurationMS, &e.Rows, &e.Cached, &e.PolicyVersion, &e.CreatedAt); err != nil {
			return ports.QueryHistoryPage{}, err
		}
		page.Items = append(page.Items, e)
	}
	if err := rows.Err(); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ports.QueryHistoryPage{}, err
	}
	return page, nil
}
