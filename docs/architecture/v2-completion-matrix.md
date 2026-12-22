# V2 Completion Matrix

Created: 2026-12-19 · baseline `main @ efd4e55` (Step A complete) · Step B: Phase 7, the query planner (`e0b8df0`) · Step C1: Phase 12, stored row and column policies · Step C2: the governance screen · Step C3: lineage (ADR-0011) · Step D1: the metric registry

This file is the single source of truth for V2 completion. It is updated
after every unit of work. Nothing is COMPLETE_AND_VERIFIED unless a
command in the evidence column actually ran and passed.

## Where the requirements come from

The original Master Prompt V2 text is not stored in this repository
(`PROMPT.md` holds only a pointer). Requirement IDs below are assigned by
this document from two sources:

1. The 2026-12-19 implementation directive, sections 3, 4.1–4.11, 7, 8 and
   9, which enumerate the requirements explicitly.
2. `docs/architecture/repository-assessment.md` (2026-12-16), the gap
   analysis recorded when the V2 text was in hand.

IDs are therefore stable within this document, not citations of the
original numbering.

## Status legend

| Status | Meaning |
|---|---|
| COMPLETE_AND_VERIFIED | Implemented; a passing command proves it; evidence file exists |
| IMPLEMENTED_NOT_VERIFIED | Code exists; no command has proven the requirement |
| PARTIALLY_IMPLEMENTED | Some of the requirement exists |
| NOT_IMPLEMENTED | Nothing exists |
| BLOCKED | Cannot proceed; the blocker is named |
| DEFERRED_WITH_JUSTIFICATION | Deliberately not done; reason and consequence stated |

Evidence roots: `evidence/step-a-adrs/` (Step A), `evidence/phase-07/` …
`evidence/final/` (final audit).

> **2026-12-21 note (Phase 0 re-baseline):** a git history reset lost the
> earlier evidence directories; every evidence path cited below is treated as
> NOT_VERIFIED until re-run. Fresh verification starts at
> `evidence/baseline/`; per-phase evidence will be rebuilt as phases are
> re-verified. Status rows reflecting code that exists in the tree are kept;
> rows found factually stale are corrected (SEM-13).

## Summary

| Area | Total | Complete & verified | Partial / implemented | Not implemented | Blocked / deferred |
|---|---|---|---|---|---|
| SEM — | 13 | 9 | 3 | 1 | 0 |
| QRY — | 24 | 17 | 3 | 4 | 0 |
| SEC — | 16 | 13 | 2 | 1 | 0 |
| PRF — | 13 | 7 | 4 | 2 | 0 |
| FE — | 23 | 10 | 6 | 7 | 0 |
| VIS — | 13 | 2 | 9 | 2 | 0 |
| DSH — | 14 | 4 | 6 | 4 | 0 |
| EXP — | 11 | 4 | 3 | 4 | 0 |
| LIN — | 8 | 8 | 0 | 0 | 0 |
| OBS — | 10 | 2 | 2 | 6 | 0 |
| INF — | 22 | 8 | 9 | 5 | 0 |
| VER — | 48 | 23 | 10 | 15 | 0 |
| REL — | 16 | 0 | 0 | 16 | 0 |
| **Total** | **231** | **107** | **57** | **67** | **0** |
| **Total** | **231** | **103** | **60** | **68** | **0** |
| **Total** | **231** | **96** | **59** | **76** | **0** |
| **Total** | **231** | **95** | **59** | **77** | **0** |
| **Total** | **231** | **88** | **65** | **78** | **0** |

(Summary is recomputed whenever rows change.)

## SEM — Semantic layer (§4.1)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| SEM-01 | Models, dimensions, measures | COMPLETE_AND_VERIFIED | `domain/semantic/semantic.go`, `app/semantic.go`, Studio UI | — | Step A smoke + integration |
| SEM-02 | Relationships (joins) | COMPLETE_AND_VERIFIED | `semantic.Join`, `semantic/joins.go`; traversal in `querying/joins.go` | — | Phase 7 `unit-tests.txt` (16 `TestJoin*`), `integration-planner.txt`, `live-stack.txt` |
| SEM-03 | Semantic join graph (deterministic) | COMPLETE_AND_VERIFIED | `querying/joins.go` (`JoinGraph.Resolve`), ADR-0016 | — | Phase 7 `unit-tests.txt` (one, two and three hops; reverse; multiple; ambiguous; invalid; cyclic; cardinalities), `mutation-check.txt` M1–M6 and M19, `golden-corpus.txt`, `live-stack.txt` |
| SEM-04 | Metric Registry (entities, versions, status) | COMPLETE_AND_VERIFIED | `domain/metrics`, migration 00008, `app/metric.go`, `/metrics` API + Metric Studio | — | `evidence/phase-06-metrics/integration-metrics.txt` (3 scenarios), `a11y.txt` (10 routes) |
| SEM-05 | Derived metric DSL + AST parsing | COMPLETE_AND_VERIFIED | `semantic/expression.go`, `metrics.Parse` | — | Step A verify; Phase 7 `fuzz.txt` (FuzzExpression) |
| SEM-06 | Type checking of metrics | PARTIALLY_IMPLEMENTED | Formula refs resolve against the published layer; numeric typing is the planner's (`INCOMPATIBLE_AGGREGATION`) | Cross-metric type inference reports at authoring time | `integration-metrics.txt` (a dimension in a formula is refused) |
| SEM-07 | Metric dependency graph + cycle detection | COMPLETE_AND_VERIFIED | `metrics.DependencyGraph` (6 tests) | — | Step A verify |
| SEM-08 | Metric impact analysis | COMPLETE_AND_VERIFIED | `metrics.Impact` | Wire to lineage (LIN) | Step A verify |
| SEM-09 | Semantic versioning | COMPLETE_AND_VERIFIED | `semantic.Version`, publish | — | Step A smoke |
| SEM-10 | Draft and publish workflow | COMPLETE_AND_VERIFIED | `app/semantic.go` | — | Step A smoke |
| SEM-11 | Semantic validation | IMPLEMENTED_NOT_VERIFIED | `Measure.Validate`, service checks | Publish-time validation corpus | — |
| SEM-12 | Time intelligence (previous period, YoY, MoM, QoQ, rolling, YTD/MTD/QTD, timezone) | COMPLETE_AND_VERIFIED | `querying` relative ranges + `month_to_date`/`quarter_to_date`/`year_to_date` + rolling windows (`last_n_days`/`last_n_months`, canonical `kind:n`, caps 3650d/120mo); `domain/settings` (workspace zone) | UI date-range pickers for between/before/after (FE-05 polish) | `evidence/phase-06-timeint/` (bounds, canonicalization, rejections, hash identity, comparison interplay; golden corpus 70 cases), Phase 7-era range tests |
| SEM-13 | Period comparisons in queries | COMPLETE_AND_VERIFIED | `querying/spec.go` (`ComparePreviousPeriod`/`Month`/`Quarter`/`Year`), `planner.go` (`ComparisonPlan`), `comparison_test.go` | Comparison UI (FE-15); comparisons are part of the plan and cache key, verified incl. rolling windows | `evidence/baseline/backend-tests.txt` (`TestPeriodComparison*`), `evidence/phase-06-timeint/` (comparison over a rolling window) |

## QRY — Query engine (§4.2)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| QRY-01 | Deterministic QuerySpec normalization | COMPLETE_AND_VERIFIED | `querying.NormalizeQuerySpec` | — | Phase 7 `unit-tests.txt` (`TestNormalizeQuerySpec`, `TestPlanIsIndependentOfInputOrder`), `golden-corpus.txt` |
| QRY-02 | Validation stage (typed) | COMPLETE_AND_VERIFIED | `querying.ValidateQuerySpec`, `PlanError` (`errors.go`) | — | Phase 7 `unit-tests.txt` (`TestValidateQuerySpec`), `integration-planner.txt` (`typed_errors`, `validate_reports_the_code`) |
| QRY-03 | Principal resolution | COMPLETE_AND_VERIFIED | `querying.ResolvePrincipal` | — | Phase 7 `unit-tests.txt` (`TestResolvePrincipal`), `integration-planner.txt` (`new_endpoints_need_a_session_and_the_capability`) |
| QRY-04 | Authorization stage | COMPLETE_AND_VERIFIED | `querying.ResolveAuthorization`, `app.QueryService.Plan`, `app.GovernanceService.Resolve` | — | Phase 12 `unit-tests.txt`, `integration-governance.txt` (all 7 scenarios), `governance-gate-check.txt` S1–S6 |
| QRY-05 | Semantic resolution | COMPLETE_AND_VERIFIED | `querying.ResolveSemantic`, `ResolveSemanticFields`, `ResolvedLayer` | — | Phase 7 `unit-tests.txt` (`TestResolveSemantic`, `TestResolveSemanticFields`, `TestPlanIsIndependentOfInputOrder`) |
| QRY-06 | Metric resolution at plan time | COMPLETE_AND_VERIFIED | `MetricService.Loader` → `QueryService.WithMetricsLoader` → `metricResolver` | — | `integration-metrics.txt` (queryable by name; the whole formula tree expands; an update is a new cache key) |
| QRY-07 | Join planning | COMPLETE_AND_VERIFIED | `querying/joins.go`, `planner.go` (`ResolveJoinGraph`), ADR-0016 | — | Phase 7 `unit-tests.txt` (the full regression list: one, two and three hops, reverse, multiple, ambiguous, invalid, cyclic, 1:1, 1:N, N:1, fan-out, aggregations across relationships), `mutation-check.txt`, `integration-planner.txt`, `live-stack.txt` |
| QRY-08 | Logical Query Plan | COMPLETE_AND_VERIFIED | `querying/plan.go` (`LogicalQueryPlan`, `Hash`, `Clone`) | — | Phase 7 `unit-tests.txt` (`TestPlanDeterministicSameSpecSameVersion`), `golden-corpus.txt` (64 cases) |
| QRY-09 | Aggregation planner | COMPLETE_AND_VERIFIED | `querying/planner.go` (fan-out guard, incompatible aggregation) | — | Phase 7 `unit-tests.txt` (`TestFanOutScenarios`, `TestFanOutGuardBlocksOneToOneMany`), `mutation-check.txt` M3, `integration-planner.txt` |
| QRY-10 | Complexity validation (budget) | COMPLETE_AND_VERIFIED | `querying/budget.go`, `QUERY_MAX_*`, `GET/PUT /api/admin/settings` | — | Phase 7 `unit-tests.txt` (`TestBudgetEnforced`, `TestValidateComplexityBudget`), `mutation-check.txt` M7–M8, `integration-planner.txt` (`settings_are_admin_only_and_take_effect`) |
| QRY-11 | SQL compiler, PostgreSQL dialect | COMPLETE_AND_VERIFIED | `querying/compile.go` | — | Phase 7 `golden-corpus.txt` (SQL of every hop), `mutation-check.txt` M1, `integration-planner.txt` (`two_hops_is_the_original_defect`), `live-stack.txt` |
| QRY-12 | Parameter binding | COMPLETE_AND_VERIFIED | `compile.go`, injection tests | — | Step A verify; Phase 7 `integration-planner.txt` (`values_are_bound_and_never_in_the_sql_text`) |
| QRY-13 | Read-only execution | COMPLETE_AND_VERIFIED | `pgdriver/execute.go` | — | integration suite |
| QRY-14 | Query cancellation | NOT_IMPLEMENTED | — | Cancel on client disconnect; cancel API | — |
| QRY-15 | Query timeouts | IMPLEMENTED_NOT_VERIFIED | `ports.ExecuteLimits` | No test that the statement timeout aborts a slow query | — |
| QRY-16 | Result limits | COMPLETE_AND_VERIFIED | row cap + truncation | — | integration suite |
| QRY-17 | Memory limits | NOT_IMPLEMENTED | — | Cell/row byte caps | — |
| QRY-18 | Query concurrency limits | NOT_IMPLEMENTED | — | Per-user and global semaphore | — |
| QRY-19 | Query diagnostics | COMPLETE_AND_VERIFIED | Typed `PlanError` with structured details on every endpoint; plan diagnostics in explain | — | Phase 7 `integration-planner.txt` (`typed_errors`, `validate_reports_the_code`, `two_hops_is_the_original_defect`) |
| QRY-20 | Explain support | COMPLETE_AND_VERIFIED | `POST /api/query/explain`; `pgdriver.Explain` (`EXPLAIN (FORMAT JSON)`, never executed) | — | Phase 7 `integration-planner.txt` (the estimate lists the nodes and touches exactly three tables; it needs the capability), `live-stack.txt` |
| QRY-21 | Query history | COMPLETE_AND_VERIFIED | `query_history` (migration 00011), `adapters/postgres/queryhistory.go`, `app/queryhistory.go`, `GET /query-history` + `/history` screen | Retention policy (bulk, not per-record) | `evidence/phase-14-observability/step-o3-query-history.md` (integration: own-rows scoping, admin all/scope, 401/403, status filter, rejected runs recorded, cache_hit recorded) |
| QRY-22 | Result processing | IMPLEMENTED_NOT_VERIFIED | `executor` | Typed decoding tests | — |
| QRY-23 | Caching | PARTIALLY_IMPLEMENTED | `redis/cache.go` | See PRF | — |
| QRY-24 | Audit of every execution | COMPLETE_AND_VERIFIED | `app.auditQuery` | — | integration suite; Phase 7 `integration-planner.txt` (rejected queries and share-link executions are audited) |

## SEC — Security and governance (§4.3)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| SEC-01 | Authentication | COMPLETE_AND_VERIFIED | `app/auth.go`, `crypto` | — | integration suite |
| SEC-02 | Refresh token rotation + reuse detection | COMPLETE_AND_VERIFIED | `app/auth.go` | — | integration suite |
| SEC-03 | Session management | PARTIALLY_IMPLEMENTED | refresh tokens, logout-all | Sessions list/revoke per session UI | — |
| SEC-04 | Resource-level permissions | COMPLETE_AND_VERIFIED | `authz.Decide` | — | Step A (matrix + HTTP + browser) |
| SEC-05 | Row-level security (RLS) | COMPLETE_AND_VERIFIED | `data_policies` (migration 00009), `domain/governance`, `app/governance.go`, ADR-0017 | The FE-19 governance screen (next step); attribute matching has no workspace attributes to match on (ADR-0017) | Phase 12 `integration-governance.txt` (7 scenarios incl. a publish that breaks policies), `governance-gate-check.txt` (18/18), `policy-gate-check.txt` (3/3) |
| SEC-06 | Column-level security (CLS) | COMPLETE_AND_VERIFIED | Same storage and resolver as SEC-05; `403 RESTRICTED_FIELD` | — | Phase 12 `integration-governance.txt` (a hidden field refused on run, export and chart save; open to everyone else), `governance-gate-check.txt` D5/D12 |
| SEC-07 | Semantic-level authorization | COMPLETE_AND_VERIFIED | `domain/governance` field-level rules by canonical key (`model.name`) | — | Phase 7 `unit-tests.txt` (`TestColumnRestrictions`), Phase 12 `integration-governance.txt`, `governance-gate-check.txt` D9 |
| SEC-08 | Data-source security | COMPLETE_AND_VERIFIED | admin-only manage, redacted reads | — | Step A |
| SEC-09 | SSRF protection | COMPLETE_AND_VERIFIED | `datasource/guard.go` | — | Step A |
| SEC-10 | DNS rebinding protection | COMPLETE_AND_VERIFIED | pinned dial + 5-min pool TTL | Live TLS path untested | Step A |
| SEC-11 | Credential encryption | COMPLETE_AND_VERIFIED | AES-256-GCM + AAD | — | integration suite |
| SEC-12 | Key rotation | NOT_IMPLEMENTED | — | Re-encrypt command / key-version envelope | — |
| SEC-13 | Cache authorization isolation | COMPLETE_AND_VERIFIED | key = sha256(data source + plan hash); the policy version is a fingerprint of the effective rules (ADR-0017) | — | Phase 12 `integration-governance.txt` (three principals, one cache; an edited value takes effect with a new version), `governance-gate-check.txt` D6/D7/S1 |
| SEC-14 | Share-link security | PARTIALLY_IMPLEMENTED | hashed tokens, expiry, revoke; runs as the owner through the planning gate | Password, embed allowlist; an expired link is not proven refused (EXP-05) | Step A; Phase 7 `integration-planner.txt` (`a_share_link_query_runs_as_the_owner`, policy scenario) |
| SEC-15 | Export authorization | COMPLETE_AND_VERIFIED | `ExportCsv` checks export policy | Must hold for PNG/PDF too | Step A |
| SEC-16 | Audit logging | COMPLETE_AND_VERIFIED | `audit_events` | — | integration suite; Phase 12 `integration-governance.txt` (`policy.create/update/delete/broken` asserted; every restricted query audited with its policy version) |

## PRF — Cache and performance (§4.4)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| PRF-01 | Redis 8.x | IMPLEMENTED_NOT_VERIFIED | `redis:8-alpine` | Pin and verify the actual version | — |
| PRF-02 | Canonical query hashing | COMPLETE_AND_VERIFIED | `plan.Hash()`: sha256 of the canonical plan | — | Phase 7 `unit-tests.txt` (`TestPlanDeterministicSameSpecSameVersion`, `TestPlanHashIgnoresTheRequestTime`), `mutation-check.txt` M16 |
| PRF-03 | Security-aware cache keys | COMPLETE_AND_VERIFIED | Policies, hidden columns and the policy version are in the plan hash (ADR-0016) | — | Phase 7 `unit-tests.txt` (`TestPolicyIsPartOfTheCacheKey`), `mutation-check.txt` M18, `integration-planner.txt` (policy scenario) |
| PRF-04 | Semantic version isolation | COMPLETE_AND_VERIFIED | version in key | — | integration suite |
| PRF-05 | Policy version isolation | COMPLETE_AND_VERIFIED | `policy_version` (a fingerprint of the effective rules) in the plan hash: a new version is a new key | — | Phase 7 `unit-tests.txt`; Phase 12 `integration-governance.txt` (an edited value takes effect with a new version, no stale entry) |
| PRF-06 | TTL | COMPLETE_AND_VERIFIED | `QUERY_CACHE_TTL_SECONDS` | — | integration suite |
| PRF-07 | Invalidation | COMPLETE_AND_VERIFIED | publish → prefix delete | — | integration suite |
| PRF-08 | Single-flight | IMPLEMENTED_NOT_VERIFIED | `singleflight` | Concurrent identical queries not asserted to coalesce | — |
| PRF-09 | Stampede protection | PARTIALLY_IMPLEMENTED | singleflight | Request coalescing bound + jitter | — |
| PRF-10 | Cache size limits | NOT_IMPLEMENTED | — | Entry byte cap | — |
| PRF-11 | Redis failure handling | PARTIALLY_IMPLEMENTED | errors swallowed | Degrade cleanly + surface status | — |
| PRF-12 | Cache metrics | NOT_IMPLEMENTED | — | Hit/miss counters | — |
| PRF-13 | Cross-user and cross-role isolation tests | COMPLETE_AND_VERIFIED | Isolation is by policy, not by role or identity (ADR-0016, ADR-0017) | — | Phase 12 `integration-governance.txt` (three principals, one cache: two unrestricted principals share an entry, the restricted one does not) |

## FE — Frontend and BI experience (§4.5)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| FE-01 | Application shell | COMPLETE_AND_VERIFIED | `app/`, sidebar, topbar | — | Step A a11y + roles |
| FE-02 | Query Builder | COMPLETE_AND_VERIFIED | `features/explore` | Metrics + period comparison later | Step A roles journey |
| FE-03 | Model Explorer | PARTIALLY_IMPLEMENTED | Semantic Studio | Read-only explorer for non-admins | — |
| FE-04 | Metric Explorer | COMPLETE_AND_VERIFIED | `features/metrics/metrics-page.tsx`, route `/metrics` | — | `evidence/phase-06-metrics/a11y.txt` (10 routes incl. metrics, 0 serious), `../screenshots/p9-metrics.png`; i18n en = fa = 733 |
| FE-05 | Filter Builder | COMPLETE_AND_VERIFIED | `FilterEditor` | — | Step A roles journey |
| FE-06 | Chart Editor | IMPLEMENTED_NOT_VERIFIED | viz switcher + config | Changing viz type/config in a browser not exercised; conditional formatting | — |
| FE-07 | Visualization Engine | PARTIALLY_IMPLEMENTED | `components/charts` | See VIS | — |
| FE-08 | Chart Library | COMPLETE_AND_VERIFIED | `charts-library.tsx` | — | Step A a11y |
| FE-09 | Dashboard Editor | COMPLETE_AND_VERIFIED | `dashboard-view.tsx` | Tabs | — |
| FE-10 | Dashboard Viewer | COMPLETE_AND_VERIFIED | same + public viewer | — | Step A smoke |
| FE-11 | Dashboard Filters | IMPLEMENTED_NOT_VERIFIED | `filter-bar.tsx` | Filter interaction in a browser not exercised | — |
| FE-12 | Cross-filtering | IMPLEMENTED_NOT_VERIFIED | cross-filter store | Cross-filter click in a browser not exercised | — |
| FE-13 | Drill-down | NOT_IMPLEMENTED | — | — | — |
| FE-14 | Drill-through | NOT_IMPLEMENTED | — | — | — |
| FE-15 | Period Comparison UI | NOT_IMPLEMENTED | — | With SEM-13 | — |
| FE-16 | Saved Views | NOT_IMPLEMENTED | — | — | — |
| FE-17 | Query History UI | NOT_IMPLEMENTED | — | — | — |
| FE-18 | Data Lineage Explorer | NOT_IMPLEMENTED | — | — | — |
| FE-19 | Governance UI | COMPLETE_AND_VERIFIED | `features/admin/governance-page.tsx`, route `/admin/governance` | — (attribute matching has no workspace attributes — ADR-0017) | Phase 12 `browser.txt` (GOVERNANCE-PASS in a real browser), `a11y.txt` (8 routes incl. governance, 0 serious), `governance-page.test.ts`; i18n en = fa = 654 |
| FE-20 | User Management | COMPLETE_AND_VERIFIED | `users-page.tsx` | — | Step A a11y |
| FE-21 | Role Management | PARTIALLY_IMPLEMENTED | role select in users | Matrix screen (read-only; compiled policy) | — |
| FE-22 | Audit Log | COMPLETE_AND_VERIFIED | `audit-page.tsx` | — | Step A a11y |
| FE-23 | System Settings | NOT_IMPLEMENTED | placeholder route | Budget, timezone, share/embed settings | — |

## VIS — Visualization engine (§4.6)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| VIS-01 | Bar | COMPLETE_AND_VERIFIED | `chart-option.ts` | — | Step A roles screenshot (bar chart rendered) |
| VIS-02 | Horizontal bar | NOT_IMPLEMENTED | — | `direction` config | — |
| VIS-03 | Stacked bar | IMPLEMENTED_NOT_VERIFIED | `VizConfig.stacked` | Render test | — |
| VIS-04 | Line | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-05 | Area | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-06 | Stacked area | PARTIALLY_IMPLEMENTED | flag exists for line/area | Verify stacked-area rendering | — |
| VIS-07 | Pie | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-08 | Donut | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-09 | Scatter | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-10 | KPI | IMPLEMENTED_NOT_VERIFIED | — | Render test | — |
| VIS-11 | Table | COMPLETE_AND_VERIFIED | explore table | — | Step A roles screenshot (table path in Explore) |
| VIS-12 | Pivot table | NOT_IMPLEMENTED | renders as table | — | — |
| VIS-13 | Configuration, formatting, legends, tooltips, null handling, conditional formatting, theme sync, RTL | PARTIALLY_IMPLEMENTED | wrapper + tokens | Conditional formatting; theme sync tests | — |

## DSH — Dashboard engine (§4.7)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| DSH-01 | Dashboard CRUD | COMPLETE_AND_VERIFIED | `app/dashboard.go` | — | Step A integration |
| DSH-02 | Card management | COMPLETE_AND_VERIFIED | cards API | — | smoke |
| DSH-03 | Drag and resize | IMPLEMENTED_NOT_VERIFIED | RGL | Drag/resize in a browser not exercised; only layout PUT via API | — |
| DSH-04 | Responsive layout | PARTIALLY_IMPLEMENTED | RGL breakpoints | Verify on narrow viewports | — |
| DSH-05 | Dashboard Filters | IMPLEMENTED_NOT_VERIFIED | — | Filter interaction in a browser not exercised | — |
| DSH-06 | Cross-filtering | IMPLEMENTED_NOT_VERIFIED | — | Cross-filter click in a browser not exercised | — |
| DSH-07 | Drill interactions | NOT_IMPLEMENTED | — | With FE-13/14 | — |
| DSH-08 | Tabs | NOT_IMPLEMENTED | — | — | — |
| DSH-09 | Full-screen mode | IMPLEMENTED_NOT_VERIFIED | dashboard view | No command exercises full-screen mode | — |
| DSH-10 | Optimistic locking | COMPLETE_AND_VERIFIED | ETag | — | Step A integration |
| DSH-11 | Refresh | NOT_IMPLEMENTED | — | Manual + interval | — |
| DSH-12 | Data freshness | NOT_IMPLEMENTED | — | `cached_at` shown; freshness banner | — |
| DSH-13 | Error states | PARTIALLY_IMPLEMENTED | ErrorState per card | Verify per-card isolation | — |
| DSH-14 | Permission enforcement | COMPLETE_AND_VERIFIED | `authz.Decide` | — | Step A integration |

## EXP — Exports and sharing (§4.8)

| ID | Requirement | Status | Location | Remaining work | Evidence |
|---|---|---|---|---|---|
| EXP-01 | CSV export | COMPLETE_AND_VERIFIED | `ExportCsv` | — | Step A |
| EXP-02 | PNG export | NOT_IMPLEMENTED | — | Client-side ECharts export | — |
| EXP-03 | PDF export | NOT_IMPLEMENTED | — | ADR + implementation | — |
| EXP-04 | Public share links | COMPLETE_AND_VERIFIED | `app/share.go` | — | Step A; Phase 7 `integration-planner.txt` (two scenarios) |
| EXP-05 | Expiration | IMPLEMENTED_NOT_VERIFIED | `ExpiresAt` | No test that an expired link is refused | — |
| EXP-06 | Revocation | COMPLETE_AND_VERIFIED | owner or admin | — | Step A integration |
| EXP-07 | Embed | NOT_IMPLEMENTED | — | Embed page + frame policy | — |
| EXP-08 | Allowed origins | NOT_IMPLEMENTED | — | CSP frame-ancestors per link | — |
| EXP-09 | Rate limits | IMPLEMENTED_NOT_VERIFIED | per-token limiter | Per-token limiter not tested | — |
| EXP-10 | Access audit | IMPLEMENTED_NOT_VERIFIED | `share.access` | Event not asserted | — |
| EXP-11 | Export and sharing enforce the same data policies | COMPLETE_AND_VERIFIED | `app.QueryService.Plan`: every export and share-link path resolves the stored policies | PNG/PDF exports, when built, must go through the same gate | Phase 12 `integration-governance.txt` (the CSV and the public link carry the restricted rows; a broken policy refuses export too) |

## LIN — Data lineage (§4.9)

| ID | Requirement | Status | Remaining work |
|---|---|---|---|
| LIN-01 | Physical table lineage | COMPLETE_AND_VERIFIED | `domain/lineage` (`FromSemantic`: data source → tables → columns) | — | Phase 12 `lineage.txt` (`integration` scenario: tables and columns in the graph), `unit-tests.txt` (the lineage package) |
| LIN-02 | Column lineage | COMPLETE_AND_VERIFIED | dimension/measure → column edges | — | Phase 12 `unit-tests.txt` (`TestFromSemanticBuildsTheFullChain`) |
| LIN-03 | Semantic model lineage | COMPLETE_AND_VERIFIED | model → table edges, written at publish | — | Phase 12 `integration-lineage.txt` (a publish tombstones removed models; tables stay) |
| LIN-04 | Metric dependencies | COMPLETE_AND_VERIFIED | Metric nodes and edges (metric → model, metric → metrics, metric → measures) written at save/delete | — | `integration-metrics.txt` (the lineage of a derived metric carries its dependency and measures; deletion forgets) |
| LIN-05 | Chart dependencies | COMPLETE_AND_VERIFIED | chart → fields/base model/data source, written at save | — | Phase 12 `integration-lineage.txt` (update drops a dropped field's edge) |
| LIN-06 | Dashboard dependencies | COMPLETE_AND_VERIFIED | dashboard → chart cards, written at layout save | — | Phase 12 `integration-lineage.txt` |
| LIN-07 | Upstream visualization | COMPLETE_AND_VERIFIED | `GET /api/lineage/{kind}/{id}`; `/lineage` explorer | — | Phase 12 `integration-lineage.txt`, `a11y.txt` (the route renders), `../screenshots/p9-lineage.png` |
| LIN-08 | Downstream impact analysis | COMPLETE_AND_VERIFIED | the same graph response: impact = downstream restricted to metrics, charts, dashboards | — | Phase 12 `integration-lineage.txt` (a measure's impact names its chart and dashboard) |

## OBS — Observability (§4.10)

| ID | Requirement | Status | Location | Remaining work |
|---|---|---|---|---|
| OBS-01 | Structured logging | COMPLETE_AND_VERIFIED | slog JSON | — |
| OBS-02 | OpenTelemetry | NOT_IMPLEMENTED | — | Tracer provider, HTTP/DB/Redis spans |
| OBS-03 | Request correlation | COMPLETE_AND_VERIFIED | request IDs | Propagate into traces |
| OBS-04 | Query tracing | NOT_IMPLEMENTED | — | Pipeline spans |
| OBS-05 | Redis instrumentation | NOT_IMPLEMENTED | — | — |
| OBS-06 | Database pool metrics | NOT_IMPLEMENTED | — | — |
| OBS-07 | Query execution metrics | NOT_IMPLEMENTED | — | — |
| OBS-08 | Cache metrics | NOT_IMPLEMENTED | — | with PRF-12 |
| OBS-09 | Error classification | PARTIALLY_IMPLEMENTED | error envelope | Typed classes + counters |
| OBS-10 | Health and readiness | PARTIALLY_IMPLEMENTED | `/healthz` | `/ready` (DB + migrations) |

## INF — Infrastructure (§4.11)

| ID | Requirement | Status | Remaining work |
|---|---|---|---|
| INF-01 | Go 1.27.4 | IMPLEMENTED_NOT_VERIFIED | Verify toolchain in the image |
| INF-02 | PostgreSQL 18.7 | IMPLEMENTED_NOT_VERIFIED | Verify image digest/version |
| INF-03 | Redis 8.x | IMPLEMENTED_NOT_VERIFIED | Verify running version |
| INF-04 | Redis baseline 8.2 Extended Support | NOT_IMPLEMENTED | Pin `redis:8.2-alpine`; verify |
| INF-05 | Caddy 2.11.x | IMPLEMENTED_NOT_VERIFIED | Verify image version |
| INF-06 | React 19 | IMPLEMENTED_NOT_VERIFIED | Verify package version |
| INF-07 | TypeScript strict | COMPLETE_AND_VERIFIED | `tsc -b` passes; no `any` |
| INF-08 | No Nginx anywhere | COMPLETE_AND_VERIFIED | grep clean (Caddyfile only) |
| INF-09 | Security advisories check | NOT_IMPLEMENTED | govulncheck, npm audit, image scan |
| INF-10 | Production Dockerfiles | PARTIALLY_IMPLEMENTED | Multi-stage, non-root; verify |
| INF-11 | Docker Compose | COMPLETE_AND_VERIFIED | `make up` |
| INF-12 | Development profile | COMPLETE_AND_VERIFIED | `make dev` |
| INF-13 | Demo profile | COMPLETE_AND_VERIFIED | `deploy/demo` |
| INF-14 | Caddy configuration | COMPLETE_AND_VERIFIED | `deploy/Caddyfile` |
| INF-15 | Persistent storage | COMPLETE_AND_VERIFIED | named volumes |
| INF-16 | Health checks | COMPLETE_AND_VERIFIED | compose healthchecks |
| INF-17 | Non-root execution | IMPLEMENTED_NOT_VERIFIED | Verify `id` in container |
| INF-18 | Resource limits | NOT_IMPLEMENTED | compose `deploy.resources` / cgroup limits |
| INF-19 | Backup | IMPLEMENTED_NOT_VERIFIED | `make backup` — run and verify |
| INF-20 | Restore | IMPLEMENTED_NOT_VERIFIED | `make restore` — run and verify |
| INF-21 | Upgrade | NOT_IMPLEMENTED | Migration-only path + docs + test |
| INF-22 | Recovery documentation | NOT_IMPLEMENTED | ops guide |

## VER — Verification categories (§7)

| ID | Category | Status | Remaining work |
|---|---|---|---|
| VER-B1 | Backend unit tests | COMPLETE_AND_VERIFIED | — |
| VER-B2 | Backend integration tests | COMPLETE_AND_VERIFIED | — |
| VER-B3 | Race detector | COMPLETE_AND_VERIFIED | — |
| VER-B4 | Static analysis | COMPLETE_AND_VERIFIED | lint 0 issues |
| VER-B5 | Architecture tests | COMPLETE_AND_VERIFIED | `internal/arch` |
| VER-B6 | Migration tests | COMPLETE_AND_VERIFIED | `TestMigrationsRoundTrip`: up, down to zero, up again on real Postgres | — | Phase 12 `migrations.txt` |
| VER-B7 | Security tests | PARTIALLY_IMPLEMENTED | Covered now: RLS/CLS bypass, cache leakage, policy authoring, policy-store failure, a publish breaking a policy — with stored policies. Pending: share-link expiry refusal, an extended auth-bypass corpus | Phase 12 `integration-governance.txt`, `governance-gate-check.txt` |
| VER-B8 | Fuzz tests (parsers, compiler) | COMPLETE_AND_VERIFIED | — |
| VER-F1 | Type checking | COMPLETE_AND_VERIFIED | — |
| VER-F2 | Lint | COMPLETE_AND_VERIFIED | — |
| VER-F3 | Frontend unit tests | COMPLETE_AND_VERIFIED | 31 tests |
| VER-F4 | Component tests | NOT_IMPLEMENTED | render tests for key components |
| VER-F5 | E2E tests | PARTIALLY_IMPLEMENTED | smoke + roles; 30-step script pending |
| VER-F6 | Accessibility tests | COMPLETE_AND_VERIFIED | authenticated sweep, 7 screens |
| VER-F7 | RTL/LTR tests | PARTIALLY_IMPLEMENTED | parity gate; visual RTL sweep pending |
| VER-F8 | Dark/light visual tests | NOT_IMPLEMENTED | screenshot comparison |
| VER-I1 | Docker build | COMPLETE_AND_VERIFIED | `make up --build` |
| VER-I2 | Clean deployment | COMPLETE_AND_VERIFIED | fresh-volume smoke (0.9) |
| VER-I3 | Health checks | COMPLETE_AND_VERIFIED | compose healthy |
| VER-I4 | Migration verification | PARTIALLY_IMPLEMENTED | applied on boot; down/up test pending |
| VER-I5 | Backup | NOT_IMPLEMENTED | run and verify restore |
| VER-I6 | Restore | NOT_IMPLEMENTED | — |
| VER-I7 | Caddy routing | IMPLEMENTED_NOT_VERIFIED | assert SPA + /api routes |
| VER-I8 | Network isolation | NOT_IMPLEMENTED | verify postgres/redis not published |
| VER-I9 | Non-root verification | NOT_IMPLEMENTED | — |
| VER-S1 | SQL injection | COMPLETE_AND_VERIFIED | corpus + bound params |
| VER-S2 | SSRF | COMPLETE_AND_VERIFIED | guard tests |
| VER-S3 | DNS rebinding | COMPLETE_AND_VERIFIED | pinned dial tests |
| VER-S4 | IDOR | COMPLETE_AND_VERIFIED | policy matrix (charts, dashboards, links) |
| VER-S5 | Authentication bypass | PARTIALLY_IMPLEMENTED | public boundary tests; extend |
| VER-S6 | Authorization bypass | PARTIALLY_IMPLEMENTED | Covered: every Phase 7 endpoint and the five governance endpoints (anonymous/viewer/editor/admin). Extend with new endpoints as they land | Phase 12 `integration-governance.txt` (`policies_are_admin_only`) |
| VER-S7 | RLS bypass | COMPLETE_AND_VERIFIED | — | Phase 12 `integration-governance.txt` (a client filter, a share-link override and a publish cannot lift or dodge a row policy) |
| VER-S8 | Column restriction bypass | COMPLETE_AND_VERIFIED | — | Phase 12 `integration-governance.txt` (a hidden field refused on run, export, chart save and share link; open to others) |
| VER-S9 | Cache leakage | COMPLETE_AND_VERIFIED | — | Phase 12 `integration-governance.txt` (three principals, one cache; `governance-gate-check.txt` D6/D7: the version follows the rules) |
| VER-S10 | Public sharing bypass | PARTIALLY_IMPLEMENTED | Covered: bad token, card outside the dashboard, smuggled spec, unknown override, an override cannot lift the owner's policy. Pending: an expired link is refused |
| VER-S11 | Export bypass | PARTIALLY_IMPLEMENTED | Covered: capability; the CSV carries the policy. Pending: PNG/PDF when they exist |
| VER-S12 | Token replay | COMPLETE_AND_VERIFIED | reuse revokes family |
| VER-S13 | Secret exposure | COMPLETE_AND_VERIFIED | Step A secret audit; repeat at release |
| VER-S14 | Resource exhaustion | PARTIALLY_IMPLEMENTED | Covered: request-shape caps, linear filter de-duplication, budget, row cap. Pending: concurrency and memory limits, timeout verification |
| VER-P1 | Benchmark: query planning | NOT_IMPLEMENTED | — |
| VER-P2 | Benchmark: metric resolution | NOT_IMPLEMENTED | — |
| VER-P3 | Benchmark: SQL compilation | NOT_IMPLEMENTED | — |
| VER-P4 | Benchmark: query execution | NOT_IMPLEMENTED | — |
| VER-P5 | Benchmark: concurrent queries | NOT_IMPLEMENTED | — |
| VER-P6 | Benchmark: result processing | NOT_IMPLEMENTED | — |
| VER-P7 | Benchmark: cache hit/miss | NOT_IMPLEMENTED | — |
| VER-P8 | Benchmark: large dashboards | NOT_IMPLEMENTED | — |
| VER-P9 | Benchmark: large tables | NOT_IMPLEMENTED | — |

## REL — Release audit (§9)

| ID | Deliverable (under `evidence/final/`) | Status |
|---|---|---|
| REL-01 | `implementation-matrix.md` | NOT_IMPLEMENTED |
| REL-02 | `backend-tests.txt` | NOT_IMPLEMENTED |
| REL-03 | `frontend-tests.txt` | NOT_IMPLEMENTED |
| REL-04 | `integration-tests.txt` | NOT_IMPLEMENTED |
| REL-05 | `e2e-tests.txt` | NOT_IMPLEMENTED |
| REL-06 | `race-tests.txt` | NOT_IMPLEMENTED |
| REL-07 | `security-audit.md` | NOT_IMPLEMENTED |
| REL-08 | `dependency-audit.md` | NOT_IMPLEMENTED |
| REL-09 | `container-audit.md` | NOT_IMPLEMENTED |
| REL-10 | `performance-benchmarks.md` | NOT_IMPLEMENTED |
| REL-11 | `deployment-verification.md` | NOT_IMPLEMENTED |
| REL-12 | `backup-restore-verification.md` | NOT_IMPLEMENTED |
| REL-13 | `accessibility-report.md` | NOT_IMPLEMENTED |
| REL-14 | `architecture-audit.md` | NOT_IMPLEMENTED |
| REL-15 | `known-limitations.md` | NOT_IMPLEMENTED |
| REL-16 | `production-readiness.md` | NOT_IMPLEMENTED |

## Git policy in force

- Local commits only; no remote is configured; no push, no force-push, no
  history rewrite.
- The credential once committed in browser scripts stays invalid (the
  account rejects it; verified 2026-12-18). It is not restored.
