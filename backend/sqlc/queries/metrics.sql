-- name: CreateMetric :one
INSERT INTO metrics (id, data_source_id, model_id, name, label_en, label_fa, description, formula, format, unit, decimals, status, version, owner_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: GetMetric :one
SELECT * FROM metrics WHERE id = $1;

-- name: ListMetricsByDataSource :many
SELECT * FROM metrics WHERE data_source_id = $1 ORDER BY created_at, id;

-- name: ListPublishedMetrics :many
SELECT * FROM metrics WHERE data_source_id = $1 AND status = 'published' ORDER BY name;

-- name: UpdateMetric :one
UPDATE metrics SET
    name = $2, label_en = $3, label_fa = $4, description = $5, formula = $6,
    format = $7, unit = $8, decimals = $9, status = $10, version = $11, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteMetric :exec
DELETE FROM metrics WHERE id = $1;

-- name: ReplaceMetricDependencies :exec
DELETE FROM metric_dependencies WHERE metric_id = $1;

-- name: InsertMetricDependency :exec
INSERT INTO metric_dependencies (metric_id, depends_on_id) VALUES ($1, $2);
