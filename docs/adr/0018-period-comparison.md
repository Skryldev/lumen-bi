# ADR-0018: Period comparison — one range, shifted; the answer, annotated

- Status: accepted
- Date: 2026-12-20
- Deciders: Principal engineer
- Implements: SEM-12/SEM-13 (Phase 6 remainder), on top of ADR-0016

## Context

The directive asks for period comparisons: previous period, MoM, QoQ, YoY.
The planner resolves every query through one deterministic pipeline, and the
result cache is keyed by the plan's canonical hash. A comparison is a second
query over a shifted time range — but where the shift happens, what it
applies to, and how the answers meet decide whether the feature is correct.

## Decision

### The spec carries intent, not bounds

`spec.compare = {type}` — one of `previous_period`, `previous_month`,
`previous_quarter`, `previous_year`. Nothing else: no offsets, no dates. The
planner derives the shifted bounds from the query's own time range, so a
comparison can never disagree with the range it compares.

### Exactly one user time range

The comparison shifts THE query's time range. A query with no range has
nothing to shift; a query with two ranges has an ambiguous shift. Both are
`INVALID_SPEC` at plan time, with the reason named. Policy predicates are
not user ranges: a policy that filters on time is never "compared", and a
client cannot smuggle a comparison past a policy.

### Calendar arithmetic, shape preserved

Bounds shift calendar-wise (`AddDate`), in the workspace time zone like
every other range resolution, so a daylight-saving change cannot distort a
month. The shifted bounds keep the original's shape: a date-only range
compares against date-only bounds, an instant against instants. A date-only
upper bound is widened first (June 11 through the 13th is three days), so
"previous period" is the same three days before.

### The sibling plan is the same plan

`plan.ComparisonQuery()` returns the plan cloned with the compared range's
bounds replaced and the comparison dropped. It compiles through the same
whitelisted compiler with bound parameters, executes under the same limits,
and is cached under its own key (it is a full query in its own right).
Failures are additive: if the sibling fails, the main answer stands and the
failure is logged — a broken comparison must not erase a working answer.

### The main answer is annotated, not grown

The merged result keeps the main period's rows and appends, after each
measure, `<measure> previous` and `<measure> Δ%` (percent change, one
decimal, null when the previous value is zero or not numeric). Rows are
matched on their dimension values; a row that exists only in the comparison
period does not create a main row. The merged answer is what the cache
stores under the main plan's key — the comparison bounds are part of that
key (ADR-0016), so a query comparing another period is another entry.

### The explain shows the shift

`POST /query/explain` returns the comparison with its shifted bounds, so
"What would this compare against?" is answerable before running.

## Alternatives considered

- **Window functions in one SQL statement** (`lag/over`): one round trip,
  but the compiled SQL doubles in complexity, the fan-out guard's reasoning
  no longer maps to plan nodes, and the comparison stops being cacheable as
  a plain query. Two simple queries beat one clever one here.
- **Client-side comparison** (run twice, merge in the browser): pushes the
  matching and the math to every client, and the two runs are not one
  audited, cached answer. The result table would also lose the Δ% column in
  exports.
- **Comparing without a time range** (compare against "the same query one
  year ago" by convention): the convention hides the actual bounds and
  breaks on grain. The refusal names what is missing instead.
- **Allowing the user to state both ranges**: two independent ranges are
  two queries and a spreadsheet; the feature's value is the correct pairing.

## Consequences

- A comparison doubles the executions of a compared query (the main and the
  sibling), each under its own timeout and row cap; the workspace budget
  applies to both plans equally.
- The merged shape flows through CSV export unchanged (the columns exist)
  and through the result table; charts treat the extra columns as series.
- The Explore builder shows the comparison picker only when the query has a
  relative or between range — the same condition the planner enforces.
- The generated TypeScript still carries a stale `QueryRunRequestSpec`
  alias that predates `compare` (orval keeps emitting it from an older
  inline shape); the builder assigns `compare` through a documented cast
  until that alias is retired.
