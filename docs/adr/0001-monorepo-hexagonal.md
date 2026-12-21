# ADR-0001: Monorepo with hexagonal backend architecture

- Status: accepted
- Date: 2026-12-11
- Deciders: Principal engineer

## Context

Lumen BI ships a Go API, a React SPA, an OpenAPI contract and deployment
assets that must evolve together. The backend must keep business rules
(query safety, authorization, semantic validation) independent of transport
and storage so drivers (Postgres today, others later) can be added without
touching use cases.

## Decision

One repository, four top-level areas: `api/` (OpenAPI contract, source of
truth), `backend/` (Go, hexagonal: `domain` → `app` → `ports` → `adapters`),
`frontend/` (React SPA), `deploy/` (Caddy, compose assets, demo seed).

Dependency rule, enforced by `backend/internal/arch` tests:

- `domain` imports nothing (stdlib only);
- `app` imports `domain` + `ports`;
- `adapters` implement `ports` and may import anything;
- nothing under `internal/` imports `cmd/`.

Go module: `github.com/lumenbi/backend`.

## Consequences

- Generated code (oapi-codegen, sqlc, orval) is committed and CI fails on
  drift, keeping the contract honest.
- Cross-cutting refactors touch one PR, one CI run.
- The frontend can drift in theory; OpenAPI drift check + typed client keep
  it aligned in practice.
