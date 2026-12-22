# Step O.3 — query history — 2026-12-22

Spec §10.9 / QRY-21: one structured row per execution outcome, authorized
reading, no sensitive values.

## What was built

- Migration 00011 `query_history`: user (SET NULL on account deletion,
  denormalized email), data source (denormalized name, survives source
  deletion), model, spec hash, bounded outcome class, duration, row count,
  cache flag, policy version, timestamp. Indexes on (created_at DESC) and
  (user_id, created_at DESC). Round-trip proven (`TestMigrationsRoundTrip`,
  -count=2; the tripwire now knows 11 migrations and the new table).
- Write path: the audit hook (`auditQuery`) writes the history row for
  **every** outcome — executed, cache hits, rejected (with the plan code),
  and errors. Best-effort like audit: a history failure is logged and never
  breaks a query. The caller's email resolves through a resolver (the
  access token carries only subject and role).
- Read path: `GET /api/query-history` (contract + strict handler +
  Orval client). Scoping enforced in `app.QueryHistoryService`, server-side:
  every caller sees their own rows; administrators see everyone's or scope
  with `user_id`; a non-admin naming another user gets 403 (not a silent
  re-scope). `status` filter matches the bounded class prefix
  (`rejected` matches every `rejected:<code>`).
- Frontend: `/history` (all roles, sidebar entry) — filter chips, table
  (time in the workspace locale, user, source, model, outcome badge,
  duration, rows, cache flag), pagination with totals, loading/empty/error
  states; i18n en=fa=776.

## Privacy

The row carries display metadata + the spec hash. Filter values,
credentials, and error text never enter the history (the outcome class is a
bounded set; the requested model name is display metadata). Verified by the
integration test's field sweep.

## Verification

- `TestQueryHistoryFlow` (integration, real Postgres): anonymous 401;
  editor sees exactly their own rows (executed + cache-hit + rejected);
  admin sees all; admin scopes to one user; editor scoping to another user
  is refused 403; status filters match the right classes; display metadata
  present; no filter values in the response.
- Migration round-trip twice on real PostgreSQL.
- Frontend gate: typecheck, lint, 39/39 tests, build, i18n 776=776.
- Full backend gate: see `backend-gate-o3.txt`.

## Known limitation

No retention policy yet — rows accumulate (the table is indexed for a bulk
cutoff delete; the policy lands with the operations work, tracked in the
completion matrix).
