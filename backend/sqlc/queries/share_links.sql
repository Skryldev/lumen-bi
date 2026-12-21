-- name: CreateShareLink :one
INSERT INTO share_links (id, dashboard_id, created_by, token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetShareLinkByHash :one
SELECT * FROM share_links WHERE token_hash = $1;

-- name: ListShareLinksByDashboard :many
SELECT * FROM share_links WHERE dashboard_id = $1 ORDER BY created_at DESC;

-- name: RevokeShareLink :exec
UPDATE share_links SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL;

-- name: GetShareLinkByID :one
SELECT * FROM share_links WHERE id = $1;
