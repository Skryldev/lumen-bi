-- +goose Up
-- Query history (V2 §10.9): one structured row per execution outcome,
-- written by the same audit hook that writes audit_events. It carries
-- display metadata only — the spec hash, never filter values or credentials,
-- so nothing sensitive can leak through the history view.
CREATE TABLE query_history (
    id               UUID PRIMARY KEY,
    user_id          UUID REFERENCES users(id) ON DELETE SET NULL,
    user_email       TEXT NOT NULL,
    data_source_id   UUID NOT NULL,
    data_source_name TEXT NOT NULL,
    model_name       TEXT NOT NULL,
    spec_hash        TEXT NOT NULL,
    status           TEXT NOT NULL, -- ok | cache_hit | rejected:<code> | error (bounded class)
    duration_ms      BIGINT NOT NULL,
    rows             INT NOT NULL,
    cached           BOOLEAN NOT NULL,
    policy_version   TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_query_history_created ON query_history (created_at DESC);
CREATE INDEX idx_query_history_user ON query_history (user_id, created_at DESC);

-- +goose Down
DROP TABLE query_history;
