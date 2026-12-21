# ADR-0012: API contract migrated to OpenAPI 3.1

- Status: accepted
- Date: 2026-12-18
- Deciders: Principal engineer
- Supersedes: the "spec stays at 3.0.3" clause of ADR-0002

## Context

ADR-0002 pinned `api/openapi.yaml` to OpenAPI 3.0.3 because oapi-codegen
v2.4.1 did not fully support 3.1. That left a permanent, open-ended
deviation from the V2 target with no exit condition. The gap report
(2026-12-16) flagged it as "under review" — an indefinite state.

The condition that ADR-0002 was waiting for has been met: oapi-codegen
v2.9.0 (available on the build mirror) documents native 3.1 support
(version-aware `type: [T, "null"]` nullability, `oneOf` + `const` enums,
webhooks). Staying on 3.0.3 therefore also meant staying on a generator
five minor versions behind, with kin-openapi v0.127.0 in the request path.

## Decision

**Migrate now.** `api/openapi.yaml` is OpenAPI 3.1.0 and the toolchain is
upgraded:

- `github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen` v2.4.1 →
  v2.9.0
- `github.com/oapi-codegen/runtime` v1.8.0 → v1.10.0 (required by the
  generated glue: `runtime.JSONMarshalWrite`)
- `github.com/getkin/kin-openapi` v0.127.0 → v0.153.0 (transitive)
- Orval stays at 8.52.0 (already 3.1-capable).

The 16 nullable properties are rewritten to 3.1 idioms:
`type: string` + `nullable: true` → `type: [string, "null"]`. Plain
`nullable: true` is not a 3.1 keyword and is silently ignored, which
would have changed the wire format for every optional field.

## Evidence (scratch worktree, then reproduced on main)

| Gate | Result |
|---|---|
| `go build ./...` / `go vet ./...` | pass |
| `go tool golangci-lint run` | 0 issues |
| `go test ./...` | all packages ok |
| `go test ./internal/adapters/http/` (testcontainers) | ok |
| frontend `typecheck` / `lint` / `test` (28) / `build` | pass |
| Orval output, 3.0.3 spec vs 3.1 spec | byte-identical |
| Go models, wire tags | unchanged except `metadata` |

## Consequences

- The deviation is closed; the generator is current and 3.1-only schema
  features are available for later phases.
- **Generated glue is rewritten** (~4,300 non-embedded lines): the strict
  server now writes responses through `runtime.JSONMarshalWrite` and enum
  types gain `Valid()`. Handler implementations did not change.
- **One wire-format change**: `AuditEvent.metadata` (a nullable object)
  now serializes as an absent key when nil instead of `null`. Every other
  nullable field keeps its tag and still serializes as `null`.
- `make gen` remains reproducible; drift gate unchanged.
- ADR-0002 remains valid for everything except the version pin.

## Alternatives considered

- **Accept 3.0.3 with a migration trigger.** Rejected: the trigger
  ("when a maintained generator supports 3.1") had already fired, so this
  would have been a deliberate choice to stay behind rather than a
  documented wait.
- **Upgrade the generator but keep the 3.0.3 spec.** Rejected: it takes
  most of the risk of the migration (rewritten glue, new dependencies)
  with none of the benefit.

## Rollback

Revert the migration commit. The contract is one file plus generated
output; no stored data depends on the OpenAPI version.
