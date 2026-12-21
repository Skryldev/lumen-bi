# Lumen BI — Architecture

Companion documents: `architecture/diagrams.md` (system, layering, query
pipeline, domain and lineage diagrams) · `architecture/nfr.md` (non-functional
requirements and budgets, ADR-0019) · `security.md` (threat model) ·
`adr/` (decision records) · `architecture/v2-completion-matrix.md`
(requirement-level completion).

## Overview

Lumen BI is a self-hosted BI platform: connect a read-only PostgreSQL database,
govern it with a semantic layer, build charts and dashboards, share them —
no AI, no external API keys, no raw SQL for end users.

## Repository layout

```
api/openapi.yaml      — the API contract (source of truth, OpenAPI 3.1)
backend/              — Go API (chi, hexagonal)
frontend/             — React 19 SPA (Vite, Tailwind 4, TanStack Query, ECharts)
deploy/               — Caddyfile, demo seed
docs/                 — this directory
```

## Backend architecture (hexagonal)

Dependency rule, enforced by `backend/internal/arch` tests:

```
cmd/server          composition root (wires adapters into app)
internal/domain     pure business rules — imports NOTHING (stdlib only)
internal/ports      interfaces (repos, drivers, crypto, cache)
internal/app        use cases — imports domain + ports only
internal/adapters   implementations: http (chi), postgres (sqlc), pgdriver,
                    redis, crypto
```

- **domain/authz** — the resource-level policy (ADR-0013). One function,
  `Decide(resource, action, actor, ownership)`, covers ten resources (workspace,
  datasource, semantic, metric, chart, dashboard, saved_view, share_link,
  export, query) for three roles, on top of the operation-level capability
  matrix (19 capabilities). Deny-by-default, including for admins on unknown
  resources or actions. Unit-tested as a full matrix and through the HTTP
  stack.
- **domain/datasource** — entities plus the network policy guard (ADR-0015):
  resolves and classifies every address of a connection target, always
  denies link-local, gates hosts by allowlist, and returns the validated
  addresses for the driver to dial.
- **domain/querying** — QuerySpec contract + the SQL compiler. Identifier
  whitelisting: every table/column is double-quoted after strict character
  validation; every value is a bound parameter. Derived measures compile
  through an AST with NULLIF guards on division.
- **domain/semantic** — models, dimensions, measures (aggregates + derived
  DSL), joins with cardinality, publish/versioning.
- **domain/governance** — row and column policies (ADR-0010, ADR-0017): whom
  a policy applies to, `Resolve` into the security context the planner
  applies, and `Check`, which proves a rule is applicable by planning a
  probe query with it.

## Request flow (query)

Every path to customer data — run, validate, explain, export and public
share links — goes through the same planning gate (`QueryService.Plan`).
ADR-0014 and ADR-0016 describe the design.

```
SPA → QuerySpec JSON → Caddy (/api) → chi → strict handler
  → QueryService.Plan
      policies             GovernanceService.Resolve: the principal's row and
                           column policies, read on every query, never cached
      ParseQuerySpec        strict JSON: unknown fields rejected
      NormalizeQuerySpec    trim, de-duplicate, sort (same query ⇒ same plan)
      ValidateQuerySpec     shape, operators, caps on the spec itself
      ResolvePrincipal      identified principal with a known role
      ResolveAuthorization  query capability + the principal's policies
      ResolveSemantic       the published layer, order-insensitive
      ResolveSemanticFields fields; derived measures and registry metrics
      ResolveJoinGraph      one path per model: unique shortest, or an
                            explicit join_paths, or AMBIGUOUS_JOIN_PATH
      BuildLogicalPlan      fan-out guard, filters, policies, restrictions
      ValidateComplexityBudget   default < env < stored setting
      OptimizeLogicalPlan   prune unused hops; shape check
  → Compile: LogicalQueryPlan → parameterized SQL (identifiers re-validated)
  → cache key = sha256(data source | plan hash)
  → Redis GET → hit? return. miss → singleflight → Executor
  → BEGIN READ ONLY; SET LOCAL statement/lock/idle timeout
  → SELECT ... LIMIT cap+1 (truncation detection)
  → audit event (spec hash, duration, rows, cache hit, status, policy version)
```

The plan hash covers the normalized spec, the semantic version, the plan
format, the bounds relative ranges resolved to and the principal's policies
with their version — not the request time. Two requests for "today" hours
apart share an entry; another day, or another policy, is another key.

Policies are stored rules per data source, authored by administrators and
checked at save time against the published layer. A policy that the layer
no longer supports refuses the queries of its principals with
`POLICY_BROKEN` and is reported by the publish that broke it.

`POST /query/explain` returns the plan of a spec without running it: the
hops in order, the outputs, the complexity, diagnostics and the SQL with
placeholders; with `estimate: true` it adds the data source's cost estimate
(planned, never executed).

Workspace settings — the query budget and the time zone relative ranges
resolve in — are read and changed by administrators at
`GET/PUT /api/admin/settings`; each effective value reports whether it comes
from the default, the environment or the stored setting.

## Code generation

`make gen` runs three generators from `api/openapi.yaml` (pinned via Go tool
directives and `frontend/bun.lock`):

- oapi-codegen v2.9.0 (server: models, chi glue, strict-server interface;
  the contract is OpenAPI 3.1 — ADR-0012)
- Orval (client: typed fetch functions + TanStack Query hooks)
- sqlc reads the same goose migrations the server applies

Generated code is committed; CI regenerates and fails on drift.

## Migrations

goose SQL files in `backend/migrations`, embedded into the binary, applied on
API start under a Postgres advisory lock (safe with concurrent replicas).

## Scaling notes

- Stateless API: all state lives in Postgres/Redis; replicas scale horizontally.
- Customer-DB pools are cached per connection config with small limits.
- Context cancellation propagates end-to-end; every list endpoint paginates.
- Redis does rate limiting (fixed window) and query caching (singleflight
  de-duplicates concurrent identical queries).
