# ADR-0010: Row and column security via compiled policy predicates

- Status: accepted
- Date: 2026-12-16
- Deciders: Principal engineer

## Context

Role capability checks govern platform operations, but data-level security
needs per-datasource/model predicates (row filters) and column visibility
rules that apply to every query path: /query, saved charts, dashboards,
exports, public card queries.

## Decision

`governance` domain with versioned DataAccessPolicy per data source:
- RowPolicy: principal selector (role/user/attribute match) + predicate over
  a model dimension/column (eq, neq, in, lt/lte, gt/gte, between).
- ColumnPolicy: hidden/restricted columns per principal selector.
Evaluation produces, per query principal:
- row predicates AND-ed into the WHERE clause before aggregation (never
  client-supplied);
- a column restriction set that removes or rejects restricted fields.
The compile stage applies policies after semantic resolution and before SQL
generation; the cache key includes the policy version vector so different
security contexts never share entries. Policies are admin-authored, validated
at save and publish, and cannot be overridden by client filters.

## Consequences

- Every query path must funnel through the same compiler for policy
  enforcement; direct executor use is restricted to the query service.
- Restricted-column derivation: a metric referencing a restricted column is
  itself restricted for that principal (dependency check).
