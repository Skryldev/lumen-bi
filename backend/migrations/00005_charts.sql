-- +goose Up
CREATE TABLE charts (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    data_source_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    query_spec   JSONB NOT NULL,
    viz_type     TEXT NOT NULL CHECK (viz_type IN ('bar','line','area','pie','scatter','kpi','table','pivot')),
    viz_config   JSONB NOT NULL DEFAULT '{}',
    visibility   TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','workspace')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_id, name)
);

CREATE INDEX idx_charts_owner ON charts(owner_id);
CREATE INDEX idx_charts_ds ON charts(data_source_id);

-- +goose Down
DROP TABLE charts;
