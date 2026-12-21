# Non-Functional Requirements — Lumen BI

Created: 2026-12-21 (Phase 0.5) · Recorded as ADR-0019

Status labels are load-bearing:

- **ENFORCED** — a gate or test fails when violated. Verifiable today.
- **PROPOSAL** — a target adopted for the release; measured in Phase 15
  before any SLO claim. A PROPOSAL is never quoted as a guarantee.

## 1. Correctness

| ID | Requirement | Status | Verification |
|---|---|---|---|
| NFR-C1 | Deterministic plans: same normalized spec + published semantic version ⇒ byte-identical SQL and plan hash, independent of request time or input order | ENFORCED | `TestPlanDeterministicSameSpecSameVersion`, golden corpus (64 cases) |
| NFR-C2 | Join paths are never guessed: unique-shortest or explicit, otherwise `AMBIGUOUS_JOIN_PATH` | ENFORCED | join regression suite + mutation check |
| NFR-C3 | Metric formulas parse through the AST; ambiguous/invalid expressions rejected at authoring | ENFORCED | `metrics` tests + `FuzzExpression` |
| NFR-C4 | Every published semantic version is immutable; queries resolve against a specific version | ENFORCED | publish/versioning tests |
| NFR-C5 | Migrations are round-trippable (up → down-to-zero → up) on real PostgreSQL 18.7 | ENFORCED | `TestMigrationsRoundTrip` |

## 2. Security (normative; the detailed model is `docs/security.md`)

| ID | Requirement | Status |
|---|---|---|
| NFR-S1 | Users never send SQL; every customer-data path passes the one planning gate | ENFORCED |
| NFR-S2 | All values bound; identifiers whitelist-validated twice | ENFORCED (injection corpus) |
| NFR-S3 | Row/column policies apply before aggregation on every path (run, validate, explain, export, share), never client-overridable | ENFORCED (Phase 12 scenarios + mutation checks) |
| NFR-S4 | Deny-by-default authorization, incl. admins on unknown resources | ENFORCED (full-matrix tests) |
| NFR-S5 | Credentials encrypted at rest (AES-256-GCM, AAD); secrets never logged or returned | ENFORCED |
| NFR-S6 | Fail-closed: unreadable policy store, broken policy, or missing master key refuses service; access never widens on failure | ENFORCED |
| NFR-S7 | Share links: 256-bit random tokens, hashed at rest, immediately revocable | ENFORCED |
| NFR-S8 | Dependency and container vulnerability scanning | PROPOSAL → Phase 15 (govulncheck, npm audit, image scan) |
| NFR-S9 | Analytical engine cannot reach the metadata DB or Redis; link-local always denied | ENFORCED (guard tests) |

## 3. Performance (budgets adopted as release gates; verified in Phase 15)

Defaults are the shipped configuration (`config.go`, `ports/executor.go`,
`QUERY_MAX_*` in `.env.example`); they are configurable per deployment.

| ID | Budget | Default |
|---|---|---|
| NFR-P1 | Query joins | ≤ 5 |
| NFR-P2 | Query filters | ≤ 20 |
| NFR-P3 | Group-bys | ≤ 10 |
| NFR-P4 | Measures | ≤ 20 |
| NFR-P5 | Sorts | ≤ 5 |
| NFR-P6 | Returned rows (hard cap with truncation flag) | 10,000 |
| NFR-P7 | Query points (dimensions × measures) | ≤ 100 |
| NFR-P8 | Statement timeout | 30 s |
| NFR-P9 | Lock timeout | 2 s |
| NFR-P10 | Idle-in-transaction timeout | 15 s |
| NFR-P11 | Query cache TTL | 5 min (`QUERY_CACHE_TTL_SECONDS`) |
| NFR-P12 | HTTP request body | 2 MiB (`REQUEST_MAX_BYTES`) |

| ID | PROPOSAL targets (no SLO claim until measured) | Target |
|---|---|---|
| NFR-P20 | Plan + compile (in-process, warm) | p95 < 25 ms |
| NFR-P21 | Cached query response (server-side, warm cache) | p95 < 50 ms |
| NFR-P22 | Non-cached analytical query on the demo shop dataset | p95 < 1.5 s |
| NFR-P23 | Cache hit ratio on a repeated-dashboard workload | > 60% |
| NFR-P24 | SPA first load (production build, cached static assets) | LCP < 2.5 s |

## 4. Scalability and resources

- The API is stateless; sessions state lives in PostgreSQL, disposable state
  in Redis. Replicas scale horizontally behind Caddy.
- Customer-DB pools are per-source with small limits; the metadata pool is
  separate in credentials, timeouts and observability labels (spec §2.4).
- Single-flight de-duplicates concurrent identical queries; per-source
  concurrency is bounded by pool size.
- NFR-SC1 (PROPOSAL): a replica serves ≥ 50 concurrent dashboard viewers on
  2 vCPU / 4 GB without error-rate degradation — verified with a load
  harness in Phase 15 before any claim.

## 5. Reliability and durability

| ID | Requirement | Status |
|---|---|---|
| NFR-R1 | Graceful shutdown; in-flight queries cancelled, connections drained | ENFORCED (server shutdown path) |
| NFR-R2 | Redis outage degrades to direct execution within limits — never wrong results, never unauthorized access | ENFORCED (cache failures bypass to execution; keys include the security context) |
| NFR-R3 | A Redis outage must not mark the metadata DB unhealthy | PROPOSAL → `/ready` split (Phase 14) |
| NFR-R4 | Backups: `make backup` (pg_dump gzip); restore procedure documented | ENFORCED as procedure; restore drill PROPOSAL → Phase 17 |
| NFR-R5 | RPO/RTO targets | PROPOSAL → defined after the Phase 17 restore drill, per spec §19 |

## 6. Observability

| ID | Requirement | Status |
|---|---|---|
| NFR-O1 | Structured JSON request logs with request IDs; secrets/PII excluded | ENFORCED |
| NFR-O2 | Typed error envelopes; internal errors never leak to clients | ENFORCED |
| NFR-O3 | Query audit: duration, rows, cache hit, policy version on every execution incl. rejected and share-link queries | ENFORCED |
| NFR-O4 | OpenTelemetry traces (HTTP, DB, query pipeline, Redis) | PROPOSAL → Phase 14 |
| NFR-O5 | Internal metrics endpoint (rate, errors, latency, query duration/concurrency, cache hits, pool stats, auth failures) | PROPOSAL → Phase 14 |

## 7. Maintainability

- Hexagonal dependency rules enforced by `internal/arch` tests: domain
  imports nothing, app imports domain+ports only, adapters implement ports.
- Generated code (oapi-codegen, sqlc, orval) is never hand-edited; CI fails
  on drift (`make gen-check`).
- golangci-lint with the repository's strict config must report 0 issues.
- TypeScript strict mode; no `any`; ESLint 0 errors.

## 8. Compatibility and accessibility

| ID | Requirement | Status |
|---|---|---|
| NFR-A1 | PostgreSQL 18.x as analytical source; driver abstraction admits future dialects | ENFORCED (pgdriver behind `ports.DataSourceDriver`) |
| NFR-A2 | Modern evergreen browsers (last 2 major versions) | PROPOSAL |
| NFR-A3 | WCAG 2.1 AA on primary flows | ENFORCED for the swept screens (axe, authenticated); re-swept per UI phase |
| NFR-A4 | Persian RTL and English LTR parity; Jalali display over Gregorian transport | ENFORCED (i18n parity gate 739=739; Jalali via date-fns-jalali) |
| NFR-A5 | Keyboard access and visible focus; motion never blocks interaction | ENFORCED on swept screens |
