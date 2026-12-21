# ADR-0011: Lineage as maintained graph, not inferred retroactively

- Status: accepted
- Date: 2026-12-16
- Deciders: Principal engineer

## Context

Impact analysis ("what breaks if I change this measure?") needs dependency
edges across physical tables/columns, models, dimensions, measures, metrics,
charts and dashboards.

## Decision

Maintain lineage_nodes and lineage_edges written at creation/publish time
(deterministic, complete for supported entities) rather than parsing stored
JSON retroactively. Edges: uses (upstream) relationships with entity type +
id. API: upstream(id), downstream(id), impact(entity) returning affected
charts/dashboards/metrics. Physical-table edges come from semantic model
table/column mappings; metric edges from the dependency AST; chart/dashboard
edges from card references.

## Consequences

- Deleting or changing an entity must update or tombstone its edges.
- Unsupported entity kinds are out of scope and reported as such.
