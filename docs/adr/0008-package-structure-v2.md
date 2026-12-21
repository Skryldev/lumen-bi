# ADR-0008: V2 package structure — grouped files over subpackage splits

- Status: accepted
- Date: 2026-12-16
- Deciders: Principal engineer

## Context

V2 proposes ports/{repository,datasource,cache,crypto,clock,observability}
and app/{auth,datasource,...} subpackage trees. The baseline keeps ports and
app as single packages with per-concern files.

## Decision

Keep `ports` and `app` as single Go packages, organized by file naming
(`ports/repos.go`, `ports/driver.go`, `ports/cache.go`, `app/auth.go`, ...).
New domains still get their own `internal/domain/{metrics,governance,lineage}`
packages (pure domain, already the pattern). Justification:

- At the current interface count (~15 ports, ~10 services), subpackage splits
  add import churn without changing the dependency direction, which the arch
  tests already enforce.
- Go compiler enforces that adapters cannot accidentally import domain
  internals either way; the boundary value is identical.

Revisit if the port count doubles or teams split ownership.

## Consequences

- V2 tree partially deviates; the deviation is documented here per V2's
  "adjust when justified" clause.
- New observability interfaces go in `ports/observability.go` (same package).
