-- name: CreateChart :one
INSERT INTO charts (id, owner_id, name, data_source_id, query_spec, viz_type, viz_config, visibility)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetChart :one
SELECT * FROM charts WHERE id = $1;

-- name: ListChartsVisible :many
SELECT * FROM charts
WHERE owner_id = $1 OR visibility = 'workspace'
ORDER BY updated_at DESC
LIMIT $2 OFFSET $3;

-- name: CountChartsVisible :one
SELECT count(*) AS total FROM charts
WHERE owner_id = $1 OR visibility = 'workspace';

-- name: UpdateChart :one
UPDATE charts SET
    name = $2, query_spec = $3, viz_type = $4, viz_config = $5,
    visibility = $6, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteChart :exec
DELETE FROM charts WHERE id = $1;
