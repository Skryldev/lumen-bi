-- name: UpsertLineageNodes :exec
-- nodes: [{"key","kind","name","data_source_id","metadata"}, …]
INSERT INTO lineage_nodes (key, kind, name, data_source_id, metadata)
SELECT
    n->>'key',
    n->>'kind',
    n->>'name',
    NULLIF(n->>'data_source_id', '')::uuid,
    COALESCE(n->'metadata', '{}'::jsonb)
FROM jsonb_array_elements(sqlc.arg(nodes)::jsonb) AS n
ON CONFLICT (key) DO UPDATE
SET kind = EXCLUDED.kind, name = EXCLUDED.name,
    data_source_id = EXCLUDED.data_source_id, metadata = EXCLUDED.metadata,
    updated_at = now();

-- name: EnsureLineageNodes :exec
-- Insert-only: a dashboard's placeholder chart nodes must never overwrite a
-- real chart node that synced first.
INSERT INTO lineage_nodes (key, kind, name, data_source_id, metadata)
SELECT
    n->>'key',
    n->>'kind',
    n->>'name',
    NULLIF(n->>'data_source_id', '')::uuid,
    COALESCE(n->'metadata', '{}'::jsonb)
FROM jsonb_array_elements(sqlc.arg(nodes)::jsonb) AS n
ON CONFLICT (key) DO NOTHING;

-- name: UpsertLineageEdges :exec
-- edges: [{"from","to","kind"}, …]
INSERT INTO lineage_edges (from_key, to_key, kind)
SELECT e->>'from', e->>'to', COALESCE(e->>'kind', 'uses')
FROM jsonb_array_elements(sqlc.arg(edges)::jsonb) AS e
ON CONFLICT (from_key, to_key, kind) DO NOTHING;

-- name: DeleteLineageEdgesFrom :exec
DELETE FROM lineage_edges WHERE from_key = $1;

-- name: DeleteLineageNode :exec
DELETE FROM lineage_nodes WHERE key = $1;

-- name: DeleteLineageSemanticNodesNotIn :exec
-- Tombstone the semantic nodes this data source no longer has: their edges
-- cascade away with them. Tables and columns stay — they are physical facts
-- of the customer database.
DELETE FROM lineage_nodes
WHERE data_source_id = $1
  AND kind IN ('semantic_model', 'dimension', 'measure')
  AND NOT (key = ANY(SELECT jsonb_array_elements_text(sqlc.arg(kept_keys)::jsonb)));

-- name: ListLineageNodes :many
SELECT * FROM lineage_nodes;

-- name: ListLineageEdges :many
SELECT * FROM lineage_edges;
