-- name: CountUsers :one
SELECT count(*) AS total FROM users;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: CreateUser :one
INSERT INTO users (id, email, name, password_hash, role, is_active)
VALUES ($1, $2, $3, $4, $5, true)
RETURNING *;

-- name: ListUsers :many
SELECT * FROM users
WHERE ($1::text = '' OR email ILIKE '%' || $1::text || '%' OR name ILIKE '%' || $1::text || '%')
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CountUsersFiltered :one
SELECT count(*) AS total FROM users
WHERE ($1::text = '' OR email ILIKE '%' || $1::text || '%' OR name ILIKE '%' || $1::text || '%');

-- name: UpdateUserProfile :one
UPDATE users SET name = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateUserRole :one
UPDATE users SET role = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateUserActive :one
UPDATE users SET is_active = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateUserPassword :one
UPDATE users SET password_hash = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CountActiveAdmins :one
SELECT count(*) AS total FROM users WHERE role = 'admin' AND is_active = true;
