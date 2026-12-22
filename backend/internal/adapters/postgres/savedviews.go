package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lumenbi/backend/internal/domain/savedview"
	"github.com/lumenbi/backend/internal/ports"
)

// SavedViewRepo is the PostgreSQL store for saved views (V2 §10.10).
type SavedViewRepo struct{ db DBTX }

// NewSavedViewRepo wires the saved-view repository over the metadata pool.
func NewSavedViewRepo(db DBTX) *SavedViewRepo { return &SavedViewRepo{db: db} }

const savedViewColumns = `id, owner_id, name, data_source_id, query_spec,
	visibility, version, created_at, updated_at`

func scanSavedView(row pgx.Row) (savedview.SavedView, error) {
	var v savedview.SavedView
	var id, ownerID, dsID uuid.UUID
	var visibility string
	err := row.Scan(&id, &ownerID, &v.Name, &dsID, &v.Spec, &visibility, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return savedview.SavedView{}, err
	}
	v.ID, v.OwnerID, v.DataSourceID, v.Visibility = id.String(), ownerID.String(), dsID.String(), savedview.Visibility(visibility)
	return v, nil
}

// Create stores a new view.
func (r *SavedViewRepo) Create(ctx context.Context, view savedview.SavedView) (savedview.SavedView, error) {
	row := r.db.QueryRow(ctx, `
		INSERT INTO saved_views (id, owner_id, name, data_source_id, query_spec, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+savedViewColumns,
		uuid.NewString(), view.OwnerID, view.Name, view.DataSourceID, view.Spec, string(view.Visibility))
	return scanSavedView(row)
}

// Get reads one view by id.
func (r *SavedViewRepo) Get(ctx context.Context, id string) (savedview.SavedView, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return savedview.SavedView{}, ports.ErrNotFound
	}
	row := r.db.QueryRow(ctx, `SELECT `+savedViewColumns+` FROM saved_views WHERE id = $1`, parsed)
	view, err := scanSavedView(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return savedview.SavedView{}, ports.ErrNotFound
	}
	return view, err
}

// ListVisible returns the actor's own rows plus workspace-visible ones,
// newest first, with the total for pagination.
func (r *SavedViewRepo) ListVisible(ctx context.Context, actorID string, limit, offset int) ([]savedview.SavedView, int, error) {
	owner, err := uuid.Parse(actorID)
	if err != nil {
		return nil, 0, ports.ErrNotFound
	}
	var total int
	if err := r.db.QueryRow(ctx, `
		SELECT count(*) FROM saved_views
		WHERE owner_id = $1 OR visibility = 'workspace'`, owner).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+savedViewColumns+` FROM saved_views
		WHERE owner_id = $1 OR visibility = 'workspace'
		ORDER BY updated_at DESC
		LIMIT $2 OFFSET $3`, owner, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []savedview.SavedView{}
	for rows.Next() {
		var id, ownerID, dsID uuid.UUID
		var v savedview.SavedView
		var visibility string
		if err := rows.Scan(&id, &ownerID, &v.Name, &dsID, &v.Spec, &visibility, &v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, 0, err
		}
		v.ID, v.OwnerID, v.DataSourceID, v.Visibility = id.String(), ownerID.String(), dsID.String(), savedview.Visibility(visibility)
		items = append(items, v)
	}
	return items, total, rows.Err()
}

// Update stores content changes and bumps the version.
func (r *SavedViewRepo) Update(ctx context.Context, view savedview.SavedView) (savedview.SavedView, error) {
	parsed, err := uuid.Parse(view.ID)
	if err != nil {
		return savedview.SavedView{}, ports.ErrNotFound
	}
	row := r.db.QueryRow(ctx, `
		UPDATE saved_views
		SET name = $2, query_spec = $3, visibility = $4,
		    version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+savedViewColumns,
		parsed, view.Name, view.Spec, string(view.Visibility))
	updated, err := scanSavedView(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return savedview.SavedView{}, ports.ErrNotFound
	}
	return updated, err
}

// Delete removes one view.
func (r *SavedViewRepo) Delete(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM saved_views WHERE id = $1`, parsed)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotFound
	}
	return nil
}
