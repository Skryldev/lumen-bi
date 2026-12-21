-- +goose Up
CREATE TABLE metrics (
    id             UUID PRIMARY KEY,
    data_source_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    model_id       UUID NOT NULL REFERENCES semantic_models(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    label_en       TEXT NOT NULL DEFAULT '',
    label_fa       TEXT NOT NULL DEFAULT '',
    description    TEXT NOT NULL DEFAULT '',
    formula        TEXT NOT NULL,
    format         TEXT NOT NULL DEFAULT 'number' CHECK (format IN ('number','currency','percent')),
    unit           TEXT NOT NULL DEFAULT '',
    decimals       INTEGER NOT NULL DEFAULT 2,
    status         TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published')),
    version        INTEGER NOT NULL DEFAULT 1,
    owner_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (data_source_id, name)
);

CREATE INDEX idx_metrics_ds ON metrics(data_source_id);
CREATE INDEX idx_metrics_model ON metrics(model_id);

CREATE TABLE metric_dependencies (
    metric_id     UUID NOT NULL REFERENCES metrics(id) ON DELETE CASCADE,
    depends_on_id UUID NOT NULL REFERENCES metrics(id) ON DELETE CASCADE,
    PRIMARY KEY (metric_id, depends_on_id)
);

-- +goose Down
DROP TABLE metric_dependencies;
DROP TABLE metrics;
