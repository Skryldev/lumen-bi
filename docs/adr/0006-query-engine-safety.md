# ADR-0006: Query engine safety model

- Status: accepted
- Date: 2026-12-12
- Deciders: Principal engineer

## Context

End users run aggregates over customer databases. The engine must make
arbitrary SQL injection and resource exhaustion structurally impossible.

## Decision

Four independent layers:

1. **Contract**: the only execution entry point takes a validated QuerySpec;
   SQL is always compiler output. Identifier whitelisting (strict charset +
   quoting), bound parameters for every value.
2. **Compiler caps**: max joins/filters/group-bys/measures/limit; fan-out
   guard rejects one_to_many join paths for non-count_distinct measures.
3. **Execution**: BEGIN READ ONLY + SET LOCAL statement/lock/idle timeouts +
   row cap with truncation detection.
4. **Operations**: Redis rate limits (login, public share tokens), audit
   every execution with a spec hash.

Derived measures go through a recursive-descent AST parser that accepts only
identifiers, numbers, parentheses and + - * /; division compiles with
NULLIF(denominator, 0). Banned sequences (-- ; /* ' " | \\) are rejected
pre-parse as defense in depth.

## Consequences

- Plugin SQL or window functions are not expressible; extend the semantic
  layer (calculated dimensions) when needed instead.
- Cross-filtering merges filters by field name onto stored card specs —
  fields must exist in the published layer or the query 400s.
