# V2 Gap Report — §21 Phase Mapping

Updated: 2026-12-19, after Step A (closing the pending deviations),
Step B (Phase 7, the query planner) and Step C1 (Phase 12, stored row and
column policies)

Baseline: `main` after Step A · Phase 0.9 evidence in
`evidence/baseline-v2/` · Step A evidence in `evidence/step-a-adrs/` ·
Step B evidence in `evidence/phase-07/` · Step C1 evidence in
`evidence/phase-12/`

Legend: DONE · PARTIAL · NOT_STARTED · DEVIATED (ADR required)

| §21 Phase | Status | Evidence / Notes |
|---|---|---|
| 0 — Repository Discovery and Baseline | DONE | `docs/architecture/repository-assessment.md`, `docs/architecture/implementation-plan.md`, `evidence/baseline-v2/` |
| 0.5 — Product & Architecture Validation | PARTIAL | ADRs 0001–0015. **The 2026-12-16 accessibility claim is retracted** — it was a false pass over the login page (`evidence/a11y/CORRECTION-20261218-false-pass.md`). A real authenticated sweep now passes. Still missing: diagrams (text-only), formal NFR spec. |
| 1 — Foundation and Infrastructure | DONE | API contract migrated to **OpenAPI 3.1** on oapi-codegen v2.9.0 (ADR-0012); kin-openapi v0.153.0; `make gen` drift 0 (`evidence/step-a-adrs/*-gen-drift.txt`) |
| 2 — Design System & App Shell | DONE | styleguide LTR/RTL × light/dark; i18n 570=570; status badge pairs now AA (5.2 / 4.8 / 5.9) |
| 3 — Authentication & Authorization | DONE | Resource-level policy `authz.Decide` (ADR-0013): full-matrix unit test + HTTP-stack matrix test + browser journey for editor and viewer. Login limiter made a true fixed window (was extensible by retries). |
| 4 — Data Sources and Discovery | DONE | SSRF guard completes (ADR-0015): every connection dials validated addresses, TLS identity preserved, `AllowedHosts` has real semantics, connection strings quoted |
| 5 — Semantic Layer Foundation | DONE | live draft→publish; published layer readable by every role, working set admin-only |
| 6 — Metric Registry & Time Intelligence | COMPLETE | DONE: the registry end to end (ADR-0009) — storage, admin authoring with save-time checks, publish, versions, query-time resolution, plan-time resolution, lineage integration, Metric Studio (`evidence/phase-06-metrics/`). DONE (Step T, 2026-12-21): time intelligence — `previous_period`/`previous_month`/`previous_quarter`/`previous_year` comparisons (plan + cache key), `month_to_date`/`quarter_to_date`/`year_to_date`, rolling windows `last_n_days`/`last_n_months` with caps and typed rejections, workspace-zone bounds, comparison-over-rolling; Explore range picker with rolling length input, en/fa (`evidence/phase-06-timeint/`) |
| 7 — Query Planner & SQL Compiler | DONE | The ADR-0014 deviation is closed by ADR-0016: an explicit, deterministic planner. The multi-hop `ON` clause is fixed and pinned by the regression suite the directive required (one, two and three hops; reverse; multiple; ambiguous; invalid; cyclic; cardinalities; fan-out; aggregations across relationships). 20 of 20 reintroduced defects are caught; 64 golden cases; 81 M fuzz executions; the two-hop query verified on the running stack. Evidence: `evidence/phase-07/` |
| 8 — Query Execution and Cache | PARTIAL | READ ONLY tx, timeouts, row cap, singleflight. The cache key is now the hash of the canonical plan — resolved relative-date bounds and the policy context included — verified end to end with two principals on one cache. **Pending**: cancellation, timeout verification, memory and concurrency limits, stampede and size limits, cache failure handling, cache metrics |
| 9 — Query Builder | DONE | field catalog for every role (was admin-only); editor and viewer build and run queries in the browser (`*-roles.txt`) |
| 10 — Visualization Engine | PARTIAL | bar/line/area/pie-donut/scatter/KPI/table, themes, top-N. NOT_STARTED: pivot, horizontal-bar config |
| 11 — Dashboard Engine | DONE | RGL, If-Match layout, global filters, cross-filter. Drill-down/through pending (Phase 12 scope) |
| 12 — Governance & Data Lineage | PARTIAL | DONE: policy storage (migration 00009), the governance domain and service, the admin API (CRUD + "what does this user see?"), the resolver wired for every query path, policies checked against the published layer at save time, a publish reporting what it breaks (`POLICY_BROKEN`, fail-closed), policy events audited, a migration round-trip test — 7 e2e scenarios and an 18-mutation negative check (`evidence/phase-12/`, ADR-0017). DONE: the governance screen (`/admin/governance`) — authoring dialog, status badges, effective preview, bilingual, a11y-swept, exercised in a real browser (`make test-governance`). DONE: lineage (ADR-0011) — maintained graph tables, writers at publish/save/delete, `GET /api/lineage/{kind}/{id}` (upstream + downstream + impact), the `/lineage` explorer page, 4 e2e scenarios + 7 domain tests. REMAINING: metric nodes in the graph land with the registry (Step D1) |
| 13 — Exports and Sharing | PARTIAL | CSV with formula-injection sanitization; share links revocable by the dashboard owner (was admin-only); public viewer. Step B: a share link runs its queries as the dashboard's owner through the planning gate, and filter overrides on a public dashboard apply (they were silently ignored). NOT_STARTED: PNG, PDF, share password, embed allowlist, expiry refusal test |
| 14 — Administration & Observability | PARTIAL | audit UI, slog JSON, /healthz. Step B: admin settings API (query budget, workspace time zone) and a typed error model on every endpoint. NOT_STARTED: OTel traces, metrics endpoint, /ready, UI for settings and explain, query-history UI |
| 15 — Performance & Security Hardening | NOT_STARTED | Several hardening fixes landed early (see Step A). Benchmarks and scans pending |
| 16 — Documentation & Operational Readiness | PARTIAL | README, architecture, security, user guide, 15 ADRs. NOT_STARTED: full ops/upgrade/troubleshooting guides |
| 17 — Release Packaging & Final Verification | PARTIAL | compose smoke passes on the final tree. NOT_STARTED: immutable digests, version manifest, scans, release report |

## Deviations from the V2 text

| Item | ADR | State |
|---|---|---|
| OpenAPI 3.0.3 vs 3.1 | ADR-0012 (amends 0002) | **Closed** — migrated to 3.1 |
| Single role enum vs roles/permissions/user_roles tables | ADR-0013 | Documented, with the trigger and migration path for tables |
| Planner embedded in compiler | ADR-0014 | **Closed** — implemented in Step B (ADR-0016) |
| Data-source network policy default-allow for private ranges | ADR-0015 | Documented, with hardening guidance |
| React Router v7 vs TanStack Router | ADR-0004 | Documented |
| ports/app flat packages vs subpackage tree | ADR-0008 | Documented |

## Corrections to earlier claims

| Earlier claim | Reality |
|---|---|
| "a11y artifacts for 7 screens — VERIFIED (A11Y-PASS)" (2026-12-16) | False pass: the script scanned the login page. Retracted; replaced by an authenticated sweep that fails hard without a session |
| "Connection IP pinned to close the DNS-rebinding window" | True only for IP literals; hostnames were resolved again at dial. Fixed for every connection |
| "Deterministic compilation (byte-identical for same spec+version)" | True only within one day: relative dates were resolved against `time.Now()`. The planner (Step B) takes an explicit as-of time |
| "fan-out detection, complexity caps" work as designed | They do, but multi-hop `ON` clauses were wrong — never covered by a test. Fixed in Step B; each hop now joins the model it was reached from, and the mutation check reintroduces the defect on every run |
| "Deterministic compilation", second look (Step B) | Even with an explicit as-of time the optimizer was dropping the middle hop of every three-hop path. Found by the regression suite, fixed, pinned (`TestJoinThreeHop`, mutation M5) |
| "Dashboard filters narrow a public dashboard" (share-link overrides) | The overrides were silently ignored — a pointer was passed where a value was expected — so a filter on a public dashboard never applied. Fixed in Step B (`a_share_link_query_runs_as_the_owner`) |
| "Result cache is keyed by role" (earlier design note) | It is keyed by the plan hash, which includes the principal's row and column policies and their version. Two roles without policies share an entry because they must return the same rows (ADR-0016) |
| "Internal errors are not disclosed to clients" | True for the error envelope, but the query path returned database and decryption messages in an `ok:false` body. Fixed in Step B: only the executor's scrubbed messages reach the client |

## Evidence index (Step A)

All under `evidence/step-a-adrs/20261218-231449-*`:

- `-verify.txt` — `make verify` exit 0 (build, vet, lint 0 issues, backend tests incl. arch rules, frontend 28 tests, i18n 570=570)
- `-integration.txt` — testcontainers suite: 8 tests / 28 subtests, 0 fail
- `-smoke.txt` — `make smoke`: SMOKE-ALL-PASS on images built from the working tree
- `-a11y.txt` + `-p9-*.png` + `-a11y-screenshot-hashes.txt` — authenticated axe-core sweep, 7 distinct screens, 0 serious
- `-a11y-negative-checks.txt` — the sweep exits 1 on a wrong password and 2 on missing credentials
- `-roles.txt` + `-roles-*.png` — editor and viewer complete the Explore journey in a browser
- `-gen-drift.txt` — `make gen && git diff --exit-code` after the commits

## Evidence index (Step B, Phase 7)

All under `evidence/phase-07/`; every file was produced from one tree on
2026-12-19. `README.md` explains what each one shows.

- `verify.txt` — `make verify` exit 0 (build, vet, lint 0 issues, backend tests incl. integration, frontend 31 tests, i18n 571 = 571)
- `unit-tests.txt` — 96 domain tests, 181 subtests, 0 failed
- `mutation-check.txt` — 20 of 20 reintroduced defects caught by the planner suite, the original one first
- `policy-gate-check.txt` — 3 of 3 access-widening mutations of the service gate caught by the end-to-end policy scenario
- `golden-corpus.txt` — 64 reviewed cases (listed by `golden-corpus.py`)
- `fuzz.txt` — four targets, 81 M executions, 0 failing inputs
- `race.txt` — whole backend under the race detector, 0 data races
- `integration-planner.txt` — 14 scenarios through HTTP → planner → real PostgreSQL, one of them a policy on every path with cache isolation
- `smoke.txt`, `live-stack.txt`, `a11y.txt`, `roles.txt` — the rebuilt compose stack: smoke, the two-hop query on the demo shop, an authenticated axe sweep, and the editor/viewer browser journey

## Evidence index (Step C1, Phase 12)

All under `evidence/phase-12/`; every file from one tree on 2026-12-19.
`README.md` explains what each one shows.

- `verify.txt` — `make verify` exit 0 (backend incl. both integration suites, frontend 31 tests, i18n 571 = 571)
- `integration-governance.txt` — 7 scenarios: stored policies on every query path, cache isolation, "effective" preview, immediate edits, a publish that breaks policies
- `governance-gate-check.txt` — 18 of 18 access-widening mutations caught (12 in the domain rules, 6 in the service, publish and audit paths)
- `migrations.txt` — every migration up, down to zero, up again on real PostgreSQL
- `lint.txt`, `unit-tests.txt`, `race.txt`, `fuzz.txt`, `mutation-check.txt`, `policy-gate-check.txt`, `integration-planner.txt` — the whole Phase 7 battery re-run on this tree

## Priority order to close the remaining gaps

1. ~~Step B — Phase 7 planner~~ — **done** (`e0b8df0`)
2. ~~Step C1 — Phase 12 governance backend~~ — **done** (stored policies, resolver, admin API, cache isolation, migration round trip)
3. ~~Governance UI (FE-19)~~, lineage (LIN), ~~the metric registry~~ — **done**
4. Time intelligence and period comparison (Phase 6 remainder)
5. Observability: OTel, metrics endpoint, /ready; saved views; query history (Phase 14)
6. PNG/PDF export, pivot, drill-down/through (Phases 10, 11, 13)
7. Benchmarks and scans (Phase 15), ops guides (16), release report (17)
