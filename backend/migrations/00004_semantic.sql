-- +goose Up
CREATE TABLE semantic_models (
    id                    UUID PRIMARY KEY,
    data_source_id        UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    name                  TEXT NOT NULL,
    table_schema          TEXT NOT NULL DEFAULT 'public',
    table_name            TEXT NOT NULL,
    label_en              TEXT NOT NULL DEFAULT '',
    label_fa              TEXT NOT NULL DEFAULT '',
    description           TEXT NOT NULL DEFAULT '',
    hidden                BOOLEAN NOT NULL DEFAULT false,
    primary_key           TEXT,
    default_time_dimension TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (data_source_id, name)
);

CREATE TABLE semantic_dimensions (
    id          UUID PRIMARY KEY,
    model_id    UUID NOT NULL REFERENCES semantic_models(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    label_en    TEXT NOT NULL DEFAULT '',
    label_fa    TEXT NOT NULL DEFAULT '',
    type        TEXT NOT NULL CHECK (type IN ('string', 'number', 'boolean', 'time')),
    column_name TEXT NOT NULL,
    format      TEXT NOT NULL DEFAULT '',
    hidden      BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_id, name)
);

CREATE TABLE semantic_measures (
    id          UUID PRIMARY KEY,
    model_id    UUID NOT NULL REFERENCES semantic_models(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    label_en    TEXT NOT NULL DEFAULT '',
    label_fa    TEXT NOT NULL DEFAULT '',
    agg         TEXT CHECK (agg IN ('sum','avg','min','max','count','count_distinct')),
    column_name TEXT,
    format      TEXT NOT NULL DEFAULT 'number',
    decimals    INTEGER NOT NULL DEFAULT 2,
    derived     TEXT,
    hidden      BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_id, name),
    CHECK (agg IS NULL OR agg IN ('count','count_distinct') OR column_name IS NOT NULL)
);

CREATE TABLE semantic_joins (
    id          UUID PRIMARY KEY,
    model_id    UUID NOT NULL REFERENCES semantic_models(id) ON DELETE CASCADE,
    to_model_id UUID NOT NULL REFERENCES semantic_models(id) ON DELETE CASCADE,
    type        TEXT NOT NULL CHECK (type IN ('left', 'inner')),
    cardinality TEXT NOT NULL CHECK (cardinality IN ('many_to_one', 'one_to_many', 'one_to_one')),
    from_column TEXT NOT NULL,
    to_column   TEXT NOT NULL,
    UNIQUE (model_id, to_model_id)
);

CREATE TABLE semantic_versions (
    id             UUID PRIMARY KEY,
    data_source_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    number         INTEGER NOT NULL,
    published_by   UUID REFERENCES users(id) ON DELETE SET NULL,
    payload_hash   TEXT NOT NULL,
    payload        JSONB NOT NULL,
    published_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (data_source_id, number)
);

CREATE INDEX idx_sem_models_ds ON semantic_models(data_source_id);
CREATE INDEX idx_sem_dims_model ON semantic_dimensions(model_id);
CREATE INDEX idx_sem_measures_model ON semantic_measures(model_id);
CREATE INDEX idx_sem_joins_model ON semantic_joins(model_id);

-- +goose Down
DROP TABLE semantic_versions;
DROP TABLE semantic_joins;
DROP TABLE semantic_measures;
DROP TABLE semantic_dimensions;
DROP TABLE semantic_models;
