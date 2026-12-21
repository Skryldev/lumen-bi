# ADR-0009: Metric Registry as a governed domain

- Status: accepted
- Date: 2026-12-16
- Deciders: Principal engineer

## Context

Derived measures inside semantic models express calculations, but business
metrics need governance: stable IDs, owners, units, status, dependency
tracking, and impact analysis when upstream definitions change.

## Decision

A first-class `metrics` domain: Metric(formula AST, format, unit, owner,
status draft/published, version). Metrics compose semantic measures and other
metrics through a dependency graph with cycle, missing-reference and type
validation. Publication is tied to semantic versions; a metric is resolved at
query time against the published set. QuerySpec gains `metrics: [...]` which
the planner expands to the underlying measure expressions.

The formula DSL is the same recursive-descent parser as semantic derived
measures (shared AST), with NULLIF division guards and banned sequences.

## Consequences

- Metric changes require re-publishing the semantic version to take effect
  for queries; saved charts pin behavior via the published version.
- Downstream impact: publishing warns when a referenced measure/model changed.
