# ADR-0007: Query result caching

- Status: accepted
- Date: 2026-12-12
- Deciders: Principal engineer

## Context

Dashboards fire N concurrent queries; semantic layers change rarely relative
to how often the same aggregates are re-requested.

## Decision

Redis cache. Key = sha256(datasource_id | published semantic version |
canonical JSON of the spec | role). TTL via QUERY_CACHE_TTL_SECONDS (default
300 s). singleflight deduplicates concurrent identical keys. Truncated
results are never cached. Invalidate-by-prefix on semantic publish and
data-source config changes. Cache and limiter failures never fail requests.

## Consequences

- Role in the key anticipates row-level security (today roles see the same
  data, but the key shape is future-proof).
- Full-prefix invalidation on publish is conservative but correct.
