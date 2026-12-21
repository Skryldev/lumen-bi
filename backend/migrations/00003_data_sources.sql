-- +goose Up
CREATE TABLE data_sources (
    id                   UUID PRIMARY KEY,
    name                 TEXT NOT NULL,
    kind                 TEXT NOT NULL DEFAULT 'postgres' CHECK (kind IN ('postgres')),
    -- Whole connection config (including password) as AES-256-GCM ciphertext,
    -- base64. AAD binds the ciphertext to the row id.
    config_encrypted     TEXT NOT NULL,
    status               TEXT NOT NULL DEFAULT 'untested' CHECK (status IN ('untested', 'ok', 'error')),
    last_error           TEXT,
    last_introspected_at TIMESTAMPTZ,
    created_by           UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE schema_snapshots (
    id            UUID PRIMARY KEY,
    datasource_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    hash          TEXT NOT NULL,
    schema        JSONB NOT NULL,
    captured_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_snapshots_ds ON schema_snapshots(datasource_id, captured_at DESC);

-- +goose Down
DROP TABLE schema_snapshots;
DROP TABLE data_sources;
