# ADR-0016: Deterministic join planning and the identity of a query plan

- Status: accepted
- Date: 2026-12-19
- Deciders: Principal engineer
- Implements: ADR-0014 (Phase 7)

## Context

ADR-0014 refactored the embedded planner into explicit stages and left the
design of those stages open. Four questions had to be answered before the
first line was written, because each one decides what a correct query *is*:

1. **Which path reaches a model?** A model can be reachable along several
   relationships, in either direction. The baseline took the first path a
   breadth-first search happened to find — which depends on the order rows
   come out of the database.
2. **What is a wrong number?** Joining a one-to-many relationship multiplies
   the rows of everything joined before it. A sum over that path is not
   "slightly off"; it is a different quantity.
3. **When are two requests the same query?** The result cache is keyed by the
   plan. "Today" is a different range every day, and under row-level security
   the same spec means different rows for different people.
4. **How much may one query cost?** The baseline hard-coded its limits.

Building the regression suite answered a fifth question the design had not
asked: the optimizer's "unused join" pruning looked one hop ahead and so
dropped the middle hop of every three-hop path. The suite caught it; a
mutation check now keeps it caught.

## Decision

### Join resolution

- **Every relationship is traversable in both directions.** A relationship
  declared `orders → customers` serves a query rooted at `customers` too.
  Traversed backwards it is joined `ON customers.id = orders.customer_id` and
  its cardinality flips: a `many_to_one` relationship traversed from its
  target is a `one_to_many` hop.
- **Each hop joins the model it was reached from.** For
  `orders → products → categories` the second hop is
  `ON products.category_id = categories.id`. This is the fix for the
  multi-hop defect of ADR-0014.
- **The unique shortest path wins.** Longer paths are counted and reported as
  a diagnostic.
- **Equally short paths are an error, never a choice.**
  `AMBIGUOUS_JOIN_PATH` lists every candidate as
  `base -(from_column = to_column)-> model …`.
- **An explicit path settles an ambiguity.** `QuerySpec.join_paths` carries
  one entry per target model: `{to, via: [model, …]}`. When several
  relationships join the same two models an entry may pin one as
  `model#relationshipId`. A path that does not exist, that ends elsewhere,
  that visits a model twice, or that targets a model the query does not
  reference is `INVALID_JOIN_PATH`.
- **A malformed relationship does not break unrelated queries.** A
  relationship with an unknown cardinality or join type, an invalid key
  column or a missing model is dropped with a warning; a query that needs the
  model it connected is told why (`INVALID_JOIN_DEFINITION`).
- **Relationship cycles are reported and never traversed.**

### Fan-out

A `one_to_many` hop in the plan together with any aggregate other than
`COUNT(DISTINCT …)` — including one inside a derived measure or metric — is
`FAN_OUT_AGGREGATE`. The error names the relationship and the measure. The
planner does not compute sub-aggregates per relationship; that is a later,
explicit feature.

### Plan identity

A plan is a pure function of the normalized spec, the semantic version, the
as-of time, the workspace time zone, the principal's policies and the budget.
Its canonical JSON, hashed, is the cache key (together with the data source).

- In the key: the normalized spec, the semantic version, the plan format
  version, the bounds relative ranges resolved to, and the row and column
  policies with their version.
- Not in the key: the as-of timestamp itself. Two requests for "today" hours
  apart are one query; another day is another query.

### Time

- Relative ranges are half-open `[from, to)` and resolve in the workspace
  time zone with calendar arithmetic, so a daylight-saving change cannot
  shift a day by an hour. The bounds carry the zone's offset and do not
  depend on the database session's time zone. ISO weeks start on Monday.
- An explicit `between` range is half-open as well. A date-only upper bound
  means "through the end of that day" and is widened to the next day; a
  datetime bound carries its instant and is left alone.
- The workspace time zone is a workspace setting (IANA name); the database of
  zone names is embedded in the binary so it loads in a minimal image.

### Complexity budget

The budget bounds joins, filters, group-bys, measures, sorts, the row limit
and a weighted point total. Each setting resolves per field from three
layers — default, then environment (`QUERY_MAX_*`, `WORKSPACE_TIMEZONE`),
  then the value an administrator stored — and the admin API reports where
  each effective value comes from. Zero is a real limit: an administrator can
  switch joins or sorts off entirely. A stored value that no longer validates
  makes every read fail rather than silently fall back. A query over budget
  is `BUDGET_EXCEEDED` with the dimension, the current value and the limit.

### Errors

One typed error, `PlanError`, with a stable code and structured key/value
details. `FORBIDDEN` and `RESTRICTED_FIELD` are authorization decisions, not
malformed requests, and are the two planning codes answered with HTTP 403
(`RESTRICTED_FIELD` keeps its own code and names the fields); every other
planning code is a 400. A planning error is never an internal error.
Conversely, an internal failure — settings that do not resolve, policies
that cannot be looked up, credentials that do not decrypt — is never shown
to the client: only the executor's scrubbed messages are, as
`ExecutionError`.

### Boundaries

- The request shape is closed. A spec is parsed from the bytes as received
  with unknown fields rejected; a client can neither supply nor weaken a
  policy. A chart can only be saved when its spec would run for its author.
- Every path to customer data — run, validate, explain, export and public
  share links — goes through the one planning gate. A public share link runs
  its queries as the dashboard's owner, so the owner's policies apply to what
  the link exposes.
- A policy that cannot be resolved stops the query. Falling back to "no
  policy" would widen access, so the policy store being unreadable is an
  error, not an empty context.
- A row policy may filter on a column the principal cannot see; a client
  filter may not.
- A malformed policy is refused, never applied partially and never widened:
  an invalid range or a wrong value type stops the query.

## Alternatives considered

- **Pick the first shortest path.** Rejected: the choice would depend on row
  order, and two reasonable deployments of the same layer would answer
  differently. A query that depends on an unstated choice is a defect even
  when it runs.
- **Prefer the path with the better estimated cardinality.** Rejected for
  now: it needs statistics no stage provides, and it hides the choice. The
  explicit path is visible in the spec, versioned with the chart, and
  reviewable.
- **Role in the cache key.** Rejected: the role is not what changes the
  rows — the policies are, and they are in the plan. Two roles without
  policies share an entry because they must return the same rows.
- **Inclusive upper bounds.** Rejected for calendar ranges: a row stamped at
  exactly midnight would count in both "today" and "yesterday".
- **Sub-aggregates to make sums exact across one-to-many hops.** Deferred:
  correct and useful, but a separate feature with its own cost model.

## Consequences

- A multi-hop query is correct, and the golden files pin the SQL of every
  hop so a regression is a reviewable diff.
- An ambiguity is an error the user can resolve: the message lists the
  candidates and the spec has a field for the answer. Dashboards on a layer
  with two equal paths need the path stated once, when the chart is saved.
- Changing a semantic layer so that a model becomes reachable by a second,
  equally short path turns existing queries into `AMBIGUOUS_JOIN_PATH`. That
  is intended: they were silently taking one of the two before.
- The cache serves fewer entries under policies (one per policy version) and
  more within a day (relative ranges no longer change every second).
- The regression suite is checked by mutation: twenty reintroduced defects,
  the original one first, each must make it fail
  (`evidence/phase-07/mutation-check.txt`). The service gate that hands a
  policy to the planner is checked the same way with three
  access-widening mutations against the end-to-end scenario
  (`evidence/phase-07/policy-gate-check.txt`).
