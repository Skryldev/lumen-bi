-- +goose Up
-- Row- and column-level data-access policies (ADR-0010).
--
-- One row per admin-authored rule of a data source. A row policy is one
-- predicate over a published dimension; a column policy lists the fields it
-- hides. "Who" is a role and/or a single user; both empty means everyone.
-- The planner applies these to every query path; nothing here is ever
-- supplied by a client.
CREATE TABLE data_policies (
    id             UUID PRIMARY KEY,
    data_source_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('row', 'column')),
    name           TEXT NOT NULL,
    -- NULL = every non-admin role; otherwise 'editor' or 'viewer'.
    role           TEXT CHECK (role IS NULL OR role IN ('editor', 'viewer')),
    -- NULL = everyone of the role; otherwise this one user only.
    user_id        UUID REFERENCES users(id) ON DELETE CASCADE,
    -- Row policy: a canonical field key ("model.name") of a dimension, the
    -- operator, and the bound value(s) as JSON. Numbers are JSON numbers.
    field          TEXT,
    op             TEXT,
    value          JSONB,
    -- Column policy: the canonical keys of the hidden fields.
    hidden         JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled        BOOLEAN NOT NULL DEFAULT TRUE,
    created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (kind = 'row' AND field IS NOT NULL AND op IS NOT NULL)
        OR (kind = 'column' AND field IS NULL AND op IS NULL AND value IS NULL)
    )
);

CREATE INDEX idx_data_policies_ds ON data_policies(data_source_id);
CREATE INDEX idx_data_policies_user ON data_policies(user_id);

-- +goose Down
DROP TABLE data_policies;
