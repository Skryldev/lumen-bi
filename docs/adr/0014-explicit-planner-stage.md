# ADR-0014: Refactor the embedded planner into an explicit planning stage

- Status: accepted
- Date: 2026-12-18
- Deciders: Principal engineer
- Implemented by: Phase 7 (design in ADR-0016)

## Context

V2 §8.1 defines the query pipeline as discrete stages and §8.3 requires a
logical planner before SQL generation. In the baseline, planning is
embedded in `querying.Validate` and `querying.Compile`: field resolution,
join selection, the fan-out guard, limit checks and SQL rendering are
interleaved in two functions that each re-resolve everything.

That structure has produced concrete defects:

1. **Multi-hop joins compile incorrectly.** For `orders → products →
   categories` the compiler emits
   `LEFT JOIN "categories" ON "orders"."category_id" = "categories"."id"`.
   The `ON` clause always names the base table, and a hop whose model has
   no referenced field is dropped. On the demo schema the query fails
   (`orders` has no `category_id`); on a schema that happens to have such
   a column it silently joins the wrong rows. No test covered multi-hop
   joins.
2. **Join paths are chosen, not resolved.** BFS returns the first shortest
   path found. Two equally short paths are an ambiguity that is silently
   resolved by map iteration order of neighbour insertion.
3. **Relative dates are non-deterministic.** `last_7_days` is resolved
   against `time.Now()` inside the compiler, so "same spec" does not mean
   "same SQL" across days, and the cache key does not include the resolved
   bounds.
4. **There is no insertion point for policy.** Row- and column-level
   security (Phase 12) need a stage between semantic resolution and SQL
   generation. Nothing in the embedded design offers one.

## Decision

Refactor. Planning becomes an explicit, pure, deterministic stage that
produces a `LogicalQueryPlan`; the SQL compiler becomes a pure function of
that plan. The stages are:

```
ParseQuerySpec → ValidateQuerySpec → ResolvePrincipal → ResolveAuthorization
→ ResolveSemantic → ResolveMetricDependencies → ResolveJoinGraph
→ BuildLogicalPlan → ValidateComplexityBudget → OptimizeLogicalPlan
→ [SecurityPredicate | ColumnRestriction slots] → Compile
```

The plan carries scan, join, aggregate, filter, time-operation, sort and
limit nodes, plus two slots that stay empty until Phase 12: a
`SecurityPredicate` slot for row policies and a `ColumnRestriction` slot
for column policies.

Migration is done in place with the existing golden tests as the
regression guard: single-hop output must stay byte-identical. Output that
changes does so only where a defect above is fixed, and each such change
gets its own golden file.

## Alternatives considered

- **Keep the planner embedded and document it.** Rejected: the multi-hop
  defect is a direct consequence of rendering SQL while resolving
  structure, and Phase 12 cannot be added without a hook between the two.
- **Rewrite the compiler as a new package and switch over at once.**
  Rejected: no way to tell a behaviour change from a regression. In-place
  extraction under golden tests keeps the distinction.

## Consequences

- Planner stages are unit-testable in isolation, with typed inputs,
  outputs and errors.
- Determinism becomes a testable property: same spec + same semantic
  version + same as-of time ⇒ byte-identical plan and SQL.
- Join-path ambiguity becomes a typed error that lists candidates instead
  of a silent pick.
- Existing callers (`QueryService.Run`, `ValidateSpec`, chart validation)
  move from `Validate` + `Compile` to `Plan` + `Compile`.
