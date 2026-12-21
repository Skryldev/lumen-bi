-- name: CreateAuditEvent :exec
INSERT INTO audit_events (id, actor_id, actor_email, action, entity, entity_id, metadata, ip, user_agent, at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- Filters arrive as text; empty string means "no filter". Deterministic
-- inference beats nullability gymnastics here (ADR-0002 spirit: boring).
-- name: ListAuditEvents :many
SELECT * FROM audit_events
WHERE
    ($1::text = '' OR actor_id::text = $1::text)
    AND ($2::text = '' OR action = $2::text)
    AND ($3::text = '' OR entity = $3::text)
    AND ($4::text = '' OR at >= $4::text::timestamptz)
    AND ($5::text = '' OR at <= $5::text::timestamptz)
ORDER BY at DESC
LIMIT $6
OFFSET $7;

-- name: CountAuditEvents :one
SELECT count(*) AS total FROM audit_events
WHERE
    ($1::text = '' OR actor_id::text = $1::text)
    AND ($2::text = '' OR action = $2::text)
    AND ($3::text = '' OR entity = $3::text)
    AND ($4::text = '' OR at >= $4::text::timestamptz)
    AND ($5::text = '' OR at <= $5::text::timestamptz);

-- name: ListAuditEventsExport :many
SELECT * FROM audit_events
WHERE
    ($1::text = '' OR actor_id::text = $1::text)
    AND ($2::text = '' OR action = $2::text)
    AND ($3::text = '' OR entity = $3::text)
    AND ($4::text = '' OR at >= $4::text::timestamptz)
    AND ($5::text = '' OR at <= $5::text::timestamptz)
ORDER BY at DESC
LIMIT 100000;
