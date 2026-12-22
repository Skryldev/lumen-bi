-- +goose Up
-- Saved views (V2 §10.10): a named QuerySpec the caller may re-open and
-- re-run through the ordinary planning gate. Visibility and ownership
-- follow the shared content rules (authz.Decide, decideContent).
CREATE TABLE saved_views (
    id             UUID PRIMARY KEY,
    owner_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    data_source_id UUID NOT NULL REFERENCES data_sources(id) ON DELETE CASCADE,
    query_spec     JSONB NOT NULL,
    visibility     TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','workspace')),
    version        INT NOT NULL DEFAULT 1, -- bumped on every content update
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_id, name)
);

CREATE INDEX idx_saved_views_owner ON saved_views(owner_id);
CREATE INDEX idx_saved_views_ds ON saved_views(data_source_id);

-- +goose Down
DROP TABLE saved_views;
