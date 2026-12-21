-- name: CreateSemanticModel :one
INSERT INTO semantic_models (id, data_source_id, name, table_schema, table_name, label_en, label_fa, description, hidden, primary_key, default_time_dimension)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetSemanticModel :one
SELECT * FROM semantic_models WHERE id = $1;

-- name: GetSemanticModelByName :one
SELECT * FROM semantic_models WHERE data_source_id = $1 AND name = $2;

-- name: ListSemanticModels :many
SELECT * FROM semantic_models WHERE data_source_id = $1 ORDER BY name;

-- name: UpdateSemanticModel :one
UPDATE semantic_models SET
    name = $2, label_en = $3, label_fa = $4, description = $5,
    hidden = $6, primary_key = $7, default_time_dimension = $8, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteSemanticModel :exec
DELETE FROM semantic_models WHERE id = $1;

-- name: CreateSemanticDimension :one
INSERT INTO semantic_dimensions (id, model_id, name, label_en, label_fa, type, column_name, format, hidden)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetSemanticDimension :one
SELECT * FROM semantic_dimensions WHERE id = $1;

-- name: ListDimensionsByModel :many
SELECT * FROM semantic_dimensions WHERE model_id = $1 ORDER BY name;

-- Partial updates merge in the adapter (SELECT current, apply patch, plain SET).
-- name: UpdateSemanticDimension :one
UPDATE semantic_dimensions SET
    name = $2, label_en = $3, label_fa = $4, type = $5,
    column_name = $6, format = $7, hidden = $8
WHERE id = $1
RETURNING *;

-- name: DeleteSemanticDimension :exec
DELETE FROM semantic_dimensions WHERE id = $1;

-- name: CreateSemanticMeasure :one
INSERT INTO semantic_measures (id, model_id, name, label_en, label_fa, agg, column_name, format, decimals, derived, hidden)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetSemanticMeasure :one
SELECT * FROM semantic_measures WHERE id = $1;

-- name: ListMeasuresByModel :many
SELECT * FROM semantic_measures WHERE model_id = $1 ORDER BY name;

-- name: UpdateSemanticMeasure :one
UPDATE semantic_measures SET
    name = $2, label_en = $3, label_fa = $4, agg = $5, column_name = $6,
    format = $7, decimals = $8, derived = $9, hidden = $10
WHERE id = $1
RETURNING *;

-- name: DeleteSemanticMeasure :exec
DELETE FROM semantic_measures WHERE id = $1;

-- name: CreateSemanticJoin :one
INSERT INTO semantic_joins (id, model_id, to_model_id, type, cardinality, from_column, to_column)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSemanticJoin :one
SELECT * FROM semantic_joins WHERE id = $1;

-- name: ListJoinsByDataSource :many
SELECT j.* FROM semantic_joins j
JOIN semantic_models m ON m.id = j.model_id
WHERE m.data_source_id = $1;

-- name: UpdateSemanticJoin :one
UPDATE semantic_joins SET type = $2, cardinality = $3, from_column = $4, to_column = $5
WHERE id = $1
RETURNING *;

-- name: DeleteSemanticJoin :exec
DELETE FROM semantic_joins WHERE id = $1;

-- name: DeleteMeasuresByModel :exec
DELETE FROM semantic_measures WHERE model_id = $1;

-- name: DeleteDimensionsByModel :exec
DELETE FROM semantic_dimensions WHERE model_id = $1;

-- name: LatestSemanticVersion :one
SELECT * FROM semantic_versions WHERE data_source_id = $1 ORDER BY number DESC LIMIT 1;

-- name: GetSemanticVersion :one
SELECT * FROM semantic_versions WHERE data_source_id = $1 AND number = $2;

-- name: CreateSemanticVersion :one
INSERT INTO semantic_versions (id, data_source_id, number, published_by, payload_hash, payload)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;
