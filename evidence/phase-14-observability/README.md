# Phase 14 — Observability — Step O.1: readiness split — 2026-12-22

NFR-R3 / spec §17.4: readiness is separate from liveness, per-check, and a
Redis outage can never masquerade as a metadata-database failure.

## What was built

- `GET /api/ready` (contract + strict handler) and bare `/readyz` for
  container probes — same report, both public.
- Report: `{status: ready|not_ready, checks: {database, migrations, redis},
  version, time}`. 503 only when `database` fails or the applied schema
  (`goose_db_version.max(version_id)`) is below the binary's shipped
  migration version — an outrun binary is `pending`, an unreadable store is
  `fail` (fails closed).
- Redis is reported `ok|degraded` and **never gates** readiness: the cache
  bypasses to direct execution without touching correctness or
  authorization (ADR-0016/0017 semantics unchanged).
- `/healthz` intentionally keeps its DB-aware behavior: it is the compose
  self-heal probe, and the API is useless without its metadata DB. The
  readiness detail lives in /ready.
- Wiring: `migrations.LatestVersion()` (embedded FS), postgres
  `SchemaVersion.AppliedVersion`, redis `Probe` (Pinger adapter), all
  injected via `ServerOptions` and wired in cmd/server.

## Verification

- `ready_test.go` (6 tests): all-green, Redis-outage-never-gates (with the
  database check still ok), database-outage → 503 (database fail,
  migrations fail), pending migrations → 503, unreadable store fails
  closed, both route shapes agree.
- Full gate: build/vet/lint 0 issues; domain + integration suites green
  (`backend-gate.txt`).
- Live stack: verify project rebuilt; `curl /readyz` and `/api/ready`
  responses recorded in `live-ready.txt` (ready + all checks ok; the
  unauthenticated admin route stays 401).
- Orval client regenerated (readiness model + health API).
