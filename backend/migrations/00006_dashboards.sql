-- +goose Up
CREATE TABLE dashboards (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    layout       JSONB NOT NULL DEFAULT '[]',
    filters      JSONB NOT NULL DEFAULT '[]',
    settings     JSONB NOT NULL DEFAULT '{}',
    visibility   TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','workspace')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    etag         TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_dashboards_owner ON dashboards(owner_id);

CREATE TABLE dashboard_cards (
    id           UUID PRIMARY KEY,
    dashboard_id UUID NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
    chart_id     UUID REFERENCES charts(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL DEFAULT 'chart' CHECK (kind IN ('chart','text')),
    position     JSONB NOT NULL DEFAULT '{}',
    overrides    JSONB NOT NULL DEFAULT '{}',
    text         TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_cards_dashboard ON dashboard_cards(dashboard_id);

-- +goose Down
DROP TABLE dashboard_cards;
DROP TABLE dashboards;
