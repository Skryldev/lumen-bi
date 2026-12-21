-- name: CreateDataPolicy :one
INSERT INTO data_policies (id, data_source_id, kind, name, role, user_id, field, op, value, hidden, enabled, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetDataPolicy :one
SELECT * FROM data_policies WHERE id = $1;

-- name: ListDataPolicies :many
SELECT * FROM data_policies
WHERE data_source_id = $1
ORDER BY created_at, id;

-- name: UpdateDataPolicy :one
UPDATE data_policies SET
    name = $2, role = $3, user_id = $4, field = $5, op = $6, value = $7,
    hidden = $8, enabled = $9, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteDataPolicy :exec
DELETE FROM data_policies WHERE id = $1;
