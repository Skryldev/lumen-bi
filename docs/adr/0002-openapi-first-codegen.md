# ADR-0002: OpenAPI-first contract, oapi-codegen + Orval

- Status: accepted (version pin superseded by ADR-0012)
- Date: 2026-12-11
- Deciders: Principal engineer

## Context

Backend (Go/chi) and frontend (React/TanStack Query) must share one API
contract. Hand-written clients rot; hand-maintained server glue drifts from
docs. oapi-codegen v2.4.1 does not fully support OpenAPI 3.1 yet and warns
on 3.1 specs.

## Decision

`api/openapi.yaml` is the single source of truth, written first for every
endpoint (OpenAPI-first, not code-first).

- Server: `oapi-codegen` generates models + chi server glue + strict-server
  interface; handlers implement the typed interface.
- Client: `Orval` generates typed fetch client + TanStack Query hooks
  (`httpClient: 'fetch'` — no axios dependency).
- Schema: sqlc generates repositories from the same goose migrations used at
  runtime.
- Spec version was pinned to **3.0.3** (not 3.1) until oapi-codegen supported
  it. That condition was met and the contract moved to 3.1 — see ADR-0012.

GET endpoints declare explicit error responses, not a `default:` response —
Orval only generates `useQuery` hooks for operations without a default
response.

## Consequences

- `make gen` must be reproducible: tools are pinned via Go `tool` directives
  (backend) and devDependencies (frontend); CI regenerates and fails on diff.
- Generated code is never edited by hand; special cases go through spec
  extensions or wrapper code.
- All non-2xx responses share one error envelope: `{code, message, details[],
  request_id}`.
