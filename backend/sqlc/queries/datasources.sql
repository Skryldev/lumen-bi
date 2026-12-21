-- name: CreateDataSource :one
INSERT INTO data_sources (id, name, kind, config_encrypted, status, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetDataSource :one
SELECT * FROM data_sources WHERE id = $1;

-- name: ListDataSources :many
SELECT * FROM data_sources ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: CountDataSources :one
SELECT count(*) AS total FROM data_sources;

-- name: UpdateDataSourceName :one
UPDATE data_sources SET name = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: UpdateDataSourceConfig :one
UPDATE data_sources
SET config_encrypted = $2, status = 'untested', last_error = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateDataSourceStatus :one
UPDATE data_sources SET status = $2, last_error = $3, updated_at = now()
WHERE id = $1 RETURNING *;

-- name: TouchDataSourceIntrospected :one
UPDATE data_sources SET last_introspected_at = now(), updated_at = now()
WHERE id = $1 RETURNING *;

-- name: DeleteDataSource :exec
DELETE FROM data_sources WHERE id = $1;

-- name: CreateSchemaSnapshot :one
INSERT INTO schema_snapshots (id, datasource_id, hash, schema)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: LatestSchemaSnapshot :one
SELECT * FROM schema_snapshots WHERE datasource_id = $1
ORDER BY captured_at DESC LIMIT 1;
