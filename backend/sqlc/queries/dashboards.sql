-- name: CreateDashboard :one
INSERT INTO dashboards (id, owner_id, name, layout, filters, settings, visibility, etag)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetDashboard :one
SELECT * FROM dashboards WHERE id = $1;

-- name: ListDashboardsVisible :many
SELECT * FROM dashboards
WHERE owner_id = $1 OR visibility = 'workspace'
ORDER BY updated_at DESC
LIMIT $2 OFFSET $3;

-- name: CountDashboardsVisible :one
SELECT count(*) AS total FROM dashboards
WHERE owner_id = $1 OR visibility = 'workspace';

-- name: UpdateDashboardMeta :one
UPDATE dashboards SET name = $2, visibility = $3, updated_at = now(), etag = $4
WHERE id = $1
RETURNING *;

-- name: UpdateDashboardLayout :one
UPDATE dashboards SET layout = $2, filters = $3, settings = $4, updated_at = now(), etag = $5
WHERE id = $1 AND etag = $6
RETURNING *;

-- name: DeleteDashboard :exec
DELETE FROM dashboards WHERE id = $1;

-- name: ListCardsByDashboard :many
SELECT * FROM dashboard_cards WHERE dashboard_id = $1 ORDER BY created_at;

-- name: UpsertDashboardCard :one
INSERT INTO dashboard_cards (id, dashboard_id, chart_id, kind, position, overrides, text)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO UPDATE SET
    chart_id = EXCLUDED.chart_id, kind = EXCLUDED.kind,
    position = EXCLUDED.position, overrides = EXCLUDED.overrides, text = EXCLUDED.text
RETURNING *;

-- name: DeleteDashboardCards :exec
DELETE FROM dashboard_cards WHERE dashboard_id = $1;
