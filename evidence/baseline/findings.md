# Phase 0 Baseline Findings — 2026-12-21

## Defects found

### D1 — Missing `frontend/package-lock.json` (build-breaking)
`frontend/Dockerfile` ran `npm ci`, which requires a lockfile; CI's frontend
job and its npm cache also referenced it. From a clean checkout the web image
and the CI frontend job could not build. **Fixed in this baseline**: lockfile
regenerated with npm 10.9.9 / Node 22.24.0 and committed.
**Resolution update (2026-12-21, later the same day):** the repository owner
chose Bun as the frontend package manager and toolchain (commit ecfa4b2:
`oven/bun:1.5.0-alpine`, `bun.lock`). Phase 1 completed that migration
coherently — CI (setup-bun@v2, `bun install --frozen-lockfile`), Makefile,
READMEs, docs — and `frontend/package-lock.json` was removed (with a
`.gitignore` guard). D1 is closed by the Bun migration, not by the npm
lockfile; the npm-lockfile cross-platform optional-deps hole (npm cli#4828,
hit when the glibc-generated lockfile lacked musl bindings) is gone with it.

### D2 — CHANGELOG overclaim: PNG/PDF export
`CHANGELOG.md` listed "chart/dashboard PNG, dashboard PDF" exports. No PNG or
PDF implementation exists: `api/openapi.yaml` exposes only `/exports/csv`,
no backend handler or frontend code path produces PNG/PDF (the only reference
is a capability description comment in `internal/domain/authz/authz.go:89`).
**Fixed**: CHANGELOG corrected in this commit. PNG/PDF stay in the plan
(implementation-plan.md, Step X).

### D3 — Documentation/evidence divergence after history reset
Docs (gap report, security.md, assessment) cite commits (877cefb, 997a0f3,
e0b8df0) and evidence paths (`evidence/phase-07/`, `evidence/phase-12/`,
`evidence/baseline-v2/`, `evidence/step-a-adrs/`) that no longer exist after
the git history reset. Claims are re-established from fresh runs in this
directory; doc cross-references are updated where they would mislead
(assessment rewritten; others to be touched as their phases re-verify).

### D4 — Gap report understates implemented work (stale, not wrong direction)
`docs/architecture/v2-gap-report.md` lists Phase 6 time intelligence
NOT_STARTED, but the tree implements and tests `previous_period` and
`previous_year` comparisons (`domain/querying/spec.go:101-110`,
`comparison_test.go`, planner integration at `planner.go:1300,1355`, and the
plan/cache-key inclusion test). Still missing: rolling windows, YTD/MTD/QTD.
The re-baselined assessment §5 reflects the corrected state.

### D5 — Flaky integration test: `TestMigrationsRoundTrip` (fixed)
`startPostgresWithLogs` waited with `wait.ForListeningPort`, but PostgreSQL 18
binds 5432 while still initializing (`SQLSTATE 57P03`), so the first query ran
into `the database system is starting up` and the migration round-trip failed
(`backend-tests.txt`, run 2026-12-21 21:18). Any test losing this race would
fail spuriously. **Fixed**: the shared helper now waits with
`wait.ForSQL(... "pgx" ...)` (the server must answer `SELECT 1` before tests
proceed); re-verified with `-count=3` (see `backend-tests.txt` final section).

## Environment notes (not repo defects)

- The machine's default GOPROXY (`package-mirror.liara.ir`) intermittently
  fails DNS; `proxy.golang.org` persistently returns HTTP 403 for the
  `klauspost/compress@v1.20.4` zip while serving its `.info` fine (version
  exists; go.sum hashes match). Verification uses a direct-from-VCS module
  fetch for that module. The production compose build already defaults to
  `GOPROXY=https://proxy.golang.org,direct` with an overridable build arg, so
  deployment is unaffected; noted as an environment quirk.
- Local compiler is Go 1.27.5 vs the pinned `go 1.27.4` (go.mod, CI). CI
  enforces the pin; per spec §2.1 the 1.27.x advisory review is a release-phase
  obligation (tracked in assessment §4.7).
- `evidence/baseline/backend-*` files are the authoritative gate records for
  this baseline; where a gate needed retries, the retry with its resolution is
  recorded, not just the final state.

## Corrections made to docs in this commit

- `CHANGELOG.md` — PNG/PDF claim removed (D2).
- `docs/architecture/repository-assessment.md` — rewritten as the 2026-12-21
  re-baseline (inventory, verification matrix, corrected gap priority).
- `docs/architecture/implementation-plan.md` — rewritten to the verified
  remaining-gap order (Step T/O/X/H/D/V).
