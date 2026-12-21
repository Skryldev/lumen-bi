# Repository Assessment — Lumen BI V2 Baseline

Date: 2026-12-21 (Phase 0 re-baseline)
Basis: working tree after a **git history reset** — the repository contains a
single `Initial commit` (9e7bd68) plus an uncommitted tree of 620 files.
Commits referenced by earlier reports (877cefb, 997a0f3, e0b8df0) no longer
exist, and all previously produced evidence directories
(`evidence/baseline-v2/`, `evidence/step-a-adrs/`, `evidence/phase-07/`,
`evidence/phase-12/`) are gone.

**Consequence:** every claim in the earlier assessment, gap report and
security docs is classified NOT_VERIFIED as of this baseline until re-run.
Phase 0 re-ran the full verification battery from a clean environment; the
results live in `evidence/baseline/` and supersede all earlier evidence.

## 1. Repository inventory (as measured 2026-12-21)

| Area | Measured state |
| --- | --- |
| Backend (Go, `backend/`) | 140 `.go` files (33 test files), ~35,000 LOC excluding tests; go.mod pins `go 1.27.4`; chi v5, pgx v5, sqlc, goose, go-redis v9, testcontainers-go; `go tool` directives pin air, golangci-lint v2, oapi-codegen v2, sqlc |
| Domain packages | auth, authz, audit, charts, dashboard, datasource (+SSRF guard), governance, lineage, metrics, querying (planner/compiler/budget/comparison/export), semantic (DSL, joins), settings, sharing, user |
| Migrations | 10 versioned goose SQL files (app_settings → lineage) |
| API contract | `api/openapi.yaml` — OpenAPI **3.1.0**, v0.2.0, 53 paths; oapi-codegen strict server + Orval client + sqlc all generated from it |
| Query engine test corpus | 64 golden SQL cases (joins 1–3 hops, fan-out, policies, relative dates, injection corpus, rejection cases), fuzz targets, mutation checks (documented; re-run pending Phase 7 re-verification) |
| Frontend (`frontend/`) | 81 source files (~15,500 LOC excluding generated), React 19.3, TS 5.9 strict, Vite 8, Tailwind 4, TanStack Query, ECharts 6, react-grid-layout, i18next (en/fa), Vitest (7 files), Orval-generated API clients |
| Docs | 18 ADRs + template, architecture, security model, user guide, gap report, completion matrix |
| Deploy | docker-compose (web/api/postgres 18.7/redis 8, demo profile), docker-compose.dev, Caddyfile (:80, TLS deferred), demo seed (read-only `lumen_reader`), smoke script |
| CI | GitHub Actions: backend build/vet/test/lint, frontend install/lint/typecheck/test/build, gen-drift, docker builds, i18n completeness |

## 2. Verification performed in this baseline (2026-12-21)

| Gate | Result |
| --- | --- |
| `go build ./...` | PASS |
| `go vet ./...` | see `evidence/baseline/backend-build-vet.txt` |
| `go tool golangci-lint run` | see `evidence/baseline/backend-lint.txt` |
| `go test ./...` (unit + testcontainers integration) | see `evidence/baseline/backend-tests.txt` |
| Frontend `tsc -b` strict | PASS |
| ESLint | PASS |
| Vitest | PASS — 7 files, 35 tests |
| `vite build` | PASS (chunk >500 kB warning — minor debt) |
| i18n parity | PASS — en=739, fa=739 |
| npm lockfile | **REGENERATED** — `package-lock.json` was missing while `frontend/Dockerfile` requires it (`npm ci` fails without it); restored via `npm install`, to be committed |

## 3. Functionality classification (code-inspection level, re-verified where noted)

Working per code and test inspection (classification UNIT_TESTED or better only
where a suite passed in this baseline):

- Auth: setup wizard, Argon2id, JWT + rotating refresh tokens, RBAC
  (admin/editor/viewer), logout-all, password change, audit foundation.
- Authz: capability matrix + resource-level `Decide` (ADR-0013), deny-by-default.
- Data sources: CRUD, AES-256-GCM credentials, introspection, snapshots + diff,
  SSRF network policy guard (ADR-0015) with host/port/range rules.
- Semantic layer: models, dimensions, measures (aggregates + derived DSL),
  joins with cardinality, draft-from-schema, publish/versioning.
- Metric Registry: storage, authoring, publish, versions, query-time and
  plan-time resolution, lineage integration, Metric Studio UI.
- Governance: stored row/column policies (migration 00009), resolver on every
  query path, save-time applicability check, `POLICY_BROKEN` publish reporting,
  admin API + governance screen.
- Query engine: explicit deterministic planner (ADR-0016), complexity budget,
  golden SQL corpus, READ ONLY execution, timeouts, row caps, Redis cache keyed
  by plan hash (policy context included), singleflight, audit.
- Period comparison: `previous_period` and `previous_year` implemented
  (spec.go:101-110), plan and cache-key integrated — **more than the gap report
  claims**; rolling windows and YTD/MTD/QTD remain unimplemented.
- Charts/dashboards: CRUD, visibility, If-Match layout locking, global filters,
  cross-filtering, share links (hashed 256-bit tokens, revocation), public
  viewer with owner-scoped query execution, CSV export with formula-injection
  sanitization, lineage explorer UI.

Known false/overclaimed statements found and corrected in this baseline:

- `CHANGELOG.md` claimed "chart/dashboard PNG, dashboard PDF" exports; no PNG
  or PDF implementation exists anywhere (only a capability comment in
  `authz.go:89` and CSV in the contract). Corrected in this commit.
- The gap report's Phase 6 row still says time intelligence NOT_STARTED; the
  tree contains implemented + tested previous-period/previous-year comparison.

## 4. Technical debt and defects (current)

1. **Missing `package-lock.json`** — frontend Docker build (`npm ci`) and CI
   frontend job fail from a clean checkout. Regenerated in this baseline
   (commit pending). Prevents reproducible installs; must never be absent.
2. **Evidence loss** — docs reference evidence paths that do not exist.
   This baseline re-establishes `evidence/` from fresh runs.
3. `docs/security.md` and Caddyfile cite ADR numbers that no longer match the
   ADR index after the v2 ADR insertion (e.g. Caddyfile says "ADR-0006" for
   TLS scope; 0006 is the query-engine-safety ADR). Low-severity doc drift to
   fix during documentation phase.
4. Vite chunk >500 kB warning — lazy-load heavy modules (ECharts, RGL) during
   the performance phase.
5. Testcontainers suites start per-test containers; a shared suite container
   would cut integration runtime (already noted in earlier assessment).
6. GOPROXY on this machine points to a flaky mirror; compose builds already
   default to proxy.golang.org — documented in evidence README.
7. Compiler is Go 1.27.5 while go.mod/CI pin 1.27.4 — patch-level drift only;
   CI enforces the pin. Per spec §2.1, the release check must review the
   1.27.x advisory line and record the decision in an ADR before release.

## 5. Remaining gap priority (supersedes the gap report's list)

1. ~~Planner (Phase 7)~~, ~~governance backend + UI, lineage, metric registry~~ — present in tree, re-verified by this baseline's suites.
2. Time intelligence remainder (Phase 6): rolling windows, YTD/MTD/QTD, YoY/MoM/QoQ presentation deltas — comparison core already in.
3. Observability (Phase 14): OTel traces, metrics endpoint, /ready split, query-history store + UI, saved views.
4. Exports/sharing remainder (Phases 10/11/13): pivot table, drill-down/drill-through, PNG, PDF, share password, embed origin allowlist, expiry-refusal test.
5. Phase 15 hardening: benchmarks, dependency/container scans, a11y re-sweep.
6. Phase 16 docs remainder + CHANGELOG truth pass (done for PNG/PDF in this baseline).
7. Phase 17 release packaging: immutable digests, version manifest, release report.
