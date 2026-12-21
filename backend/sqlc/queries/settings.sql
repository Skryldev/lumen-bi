-- name: GetSetting :one
SELECT key, value, updated_at
FROM app_settings
WHERE key = $1;

-- name: UpsertSetting :exec
INSERT INTO app_settings (key, value)
VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value, updated_at = now();

-- name: DeleteSetting :exec
DELETE FROM app_settings WHERE key = $1;

-- name: ListSettings :many
SELECT key, value, updated_at
FROM app_settings
ORDER BY key;
