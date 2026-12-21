# ADR-0013: Resource-level authorization with a compiled policy matrix

- Status: accepted
- Date: 2026-12-18
- Deciders: Principal engineer

## Context

V2 §5.2 requires resource-level permissions over nine resources: workspace,
datasource, semantic, metric, chart, dashboard, saved_view, share_link and
export. The V2 text also anticipates `roles` / `permissions` /
`user_roles` tables.

The baseline had a single role enum, a 19-capability matrix
(`authz.Can`) and ownership checks written ad hoc inside each service.
Re-verifying it against the enforced behaviour found four defects:

1. **Declared and enforced policy disagreed.** Editors and viewers hold
   `ExploreData` and `ChartCreate`, but `DataSourceService.List/Get` and
   the published-semantic reads were admin-only. Non-admins got 403 on the
   Explore page's data-source picker and could not see the field catalog,
   so they could not use the query builder at all.
2. **Share revocation was admin-only in practice.** An editor could mint a
   public link to their own dashboard but never revoke it.
3. **`ExportData` was never checked.** The CSV export only relied on the
   query path's own capability.
4. **Two contradictory edit rules.** `authz.CanEditContent` let editors
   edit other users' workspace-visible content; the services and the UI
   enforced owner-or-admin.

## Decision

Keep the role enum. Replace scattered checks with one explicit,
deny-by-default resource-level policy function:

```go
authz.Decide(resource, action, actor, ownership) bool
```

- **Resources**: workspace, datasource, semantic, metric, chart, dashboard,
  saved_view, share_link, export, query.
- **Actions**: view, create, edit, delete, manage, run.
- **Ownership**: not applicable (instance-free questions), own, visible
  (someone else's, shared to the workspace), private (someone else's).

| Resource | admin | editor | viewer |
|---|---|---|---|
| workspace | everything | — | — |
| datasource | manage + view | view (redacted) | view (redacted) |
| semantic | manage + view published | view published | view published |
| metric | manage + view | view | view |
| chart, dashboard, saved_view | everything | create; view own + shared; edit/delete own | view own + shared |
| share_link | everything | view/create/revoke for own dashboards | — |
| export, query | run | run | run |

Rules the table encodes:

- **Workspace visibility is read-sharing only.** It never widens edit or
  delete rights. The stricter rule (already what the services and UI did)
  wins; `CanEditContent` was aligned to it.
- **Unknown resource, action or role is denied for everyone, admins
  included.** An unknown value is a programming error, not a grant.
- **Catalog reads are redacted for non-admins.** A viewer or editor sees
  `id`, `name`, `kind` and `status`; connection details, the last error
  (which can embed host names or credentials) and the creating user are
  removed by the service before anything reaches the transport layer.
- **Share links belong to their dashboard.** Ownership of the parent
  dashboard governs create, list and revoke.
- **Export is enforced on the export path**, independently of the query
  path.

Enforcement stays layered: the transport middleware checks the capability
for admin-only operations, and every service re-checks through `Decide`
before reading or writing.

### Why not `roles` / `permissions` / `user_roles` tables now

- Ownership-scoped rules ("own" vs "any") cannot be expressed as plain
  role → permission rows; they would still live in code.
- Runtime-mutable permission tables are a larger attack surface (a bug or
  injection becomes privilege escalation) unless an administrative UI and
  audit trail exist for them — neither is in scope.
- A compiled matrix is reviewable in one file, exercised exhaustively by a
  unit test, and cannot drift from a seeded data migration.

### Trigger for introducing RBAC tables

Any one of these makes the enum insufficient and starts that work:

1. Custom roles, or per-user grants on individual resources beyond
   ownership, are requested.
2. A second workspace or tenant is introduced.
3. Administrators need to change permissions without a release.

### Migration path (when triggered)

Add `roles`, `permissions`, `role_permissions` and `user_roles`. Seed them
with a migration generated from `authz.Permissions()` and the `Decide`
matrix, so the first data-driven policy is identical to the compiled one.
Replace the body of `Decide` with a cached policy lookup; its signature
stays, so services do not change. Ownership rules remain in code.

## Consequences

- Editors and viewers can use Explore: every role gets the published field
  catalog. The blind "advanced" text inputs for non-admins were removed.
- One matrix, two exhaustive tests: `TestDecideFullMatrix` (every
  resource × action × role × ownership) and `TestResourcePolicyMatrix`
  (each boundary through the real HTTP stack).
- The testcontainers stack now wires the chart, dashboard and share
  repositories; previously every such endpoint failed with a recovered
  nil-pointer 500 and the suite never noticed.
- The V2 table structure is not implemented. This is a documented
  deviation with a defined exit condition, not an omission.
- Adding a resource or action without a matrix row fails the unit test.
