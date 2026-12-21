# Implementation Plan — V2 (re-baselined 2026-12-21)

Supersedes the 2026-12-16 plan. The tree already contains the former Stages
1–4 (restructure, governance, metric registry, network guard) and part of the
later stages; the git history reset does not change the code state, only the
evidence and commit history. Priorities below reflect the verified gap, not
the original plan order.

Standing rule: every step keeps all gates green
(`make verify` + integration suites) and commits with evidence before the
next step starts. Evidence lives under `evidence/<phase-or-step>/` with a
README per directory.

## Step R (this commit) — Phase 0 re-baseline

- Re-verified the full battery from a clean environment (see
  `evidence/baseline/`).
- Restored the missing `package-lock.json` (frontend Docker + CI depend on it).
- Corrected the CHANGELOG PNG/PDF overclaim; refreshed the assessment and gap
  priority.
- Committed the tree so history and evidence can no longer diverge silently.

## Step T — Time intelligence remainder (Phase 6)

1. `domain/querying/timeint`: rolling windows (last N days/months),
   YTD/MTD/QTD with the workspace time zone parameter (the resolution
   machinery for relative ranges already exists — extend it).
2. QuerySpec surface: extend `time_comparison` and filter range helpers;
   golden tests incl. DST boundaries and Jalali non-interference.
3. Frontend: period-comparison controls in the Explore builder (display
   deltas; `previous_period`/`previous_year` already compute server-side).

## Step O — Observability (Phase 14)

4. `adapters/telemetry`: OTel tracer provider from config (no-op default),
   HTTP middleware spans, pgx/query-pipeline spans.
5. Internal metrics endpoint (admin-gated): request rate/errors/latency,
   query duration/concurrency/failures/cancellations, cache hits, pool
   stats, auth failures.
6. `/ready` split from `/health` (postgres ping + migrations current; Redis
   degradation reported separately, never conflated).
7. `query_history` table + recording in the query audit path + history screen.
8. `saved_views` resource (personal/workspace, visibility, duplication) + screen.
9. Settings UI for admin settings (budget, timezone) + explain viewer polish.

## Step X — Exports, sharing, interaction remainder (Phases 10/11/13)

10. Drill-down hierarchies + drill-through detail views (permission-aware,
    through the planning gate) and dashboard integration.
11. Pivot table visualization with explicit memory/cardinality caps.
12. PNG export (ECharts getDataURL client-side, dashboard compositor),
    PDF export ADR then implementation (headless Chromium isolated, or
    documented deferral with rationale).
13. Share-link password protection (Argon2id), embed origin allowlist,
    expiry-refusal integration test.

## Step H — Hardening & verification (Phase 15)

14. Benchmark suite (normalization, planning, compilation, cache, execution)
    with recorded environment and results; propose SLOs in an ADR.
15. Dependency scanning (govulncheck, npm audit), container scanning,
    security corpus re-run, a11y sweep re-run, visual regression pass.

## Step D — Documentation (Phase 16)

16. Ops guides: deployment, upgrade, backup/restore drill, troubleshooting.
17. ADR number-reference fix-up (security.md, Caddyfile cite stale numbers).
18. Administrator/analyst/viewer guides; finalize user-guide.

## Step V — Release (Phase 17)

19. Version manifest with image digests, fresh-deployment drill, full E2E,
    backup/restore validation, final release report with readiness verdict.

## Definition of done for every step

- Gates: build, vet, lint, unit, integration (testcontainers), frontend
  typecheck/lint/test/build, i18n parity, gen-drift.
- New behavior has tests at the layer that owns it; security claims get
  mutation or negative checks.
- Evidence saved; CHANGELOG and gap report updated; conventional commit.
