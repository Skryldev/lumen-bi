-- +goose Up
-- Lineage as a maintained graph (ADR-0011): nodes and edges written at
-- creation/publish time, not inferred from stored JSON retroactively.
--
-- Nodes are keyed by kind + a stable key: physical tables and columns by
-- their data source and name, semantic entities by their ids, charts and
-- dashboards by their ids. Edges mean "uses": from_key depends on to_key.
CREATE TABLE lineage_nodes (
    key            TEXT PRIMARY KEY,
    kind           TEXT NOT NULL CHECK (kind IN ('data_source','table','column','semantic_model','dimension','measure','metric','chart','dashboard')),
    name           TEXT NOT NULL,
    data_source_id UUID REFERENCES data_sources(id) ON DELETE CASCADE,
    metadata       JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE lineage_edges (
    from_key TEXT NOT NULL REFERENCES lineage_nodes(key) ON DELETE CASCADE,
    to_key   TEXT NOT NULL REFERENCES lineage_nodes(key) ON DELETE CASCADE,
    kind     TEXT NOT NULL DEFAULT 'uses',
    PRIMARY KEY (from_key, to_key, kind)
);

CREATE INDEX idx_lineage_edges_to ON lineage_edges(to_key);

-- +goose Down
DROP TABLE lineage_edges;
DROP TABLE lineage_nodes;
