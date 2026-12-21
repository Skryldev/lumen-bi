# ADR-0017: Stored policies, one resolver, and a version that follows the rules

- Status: accepted
- Date: 2026-12-19
- Deciders: Principal engineer
- Implements: ADR-0010 (Phase 12), on top of ADR-0016

## Context

ADR-0010 set the model for row- and column-level security: admin-authored
policies per data source, evaluated into predicates and a restriction set
that the compiler applies. Phase 7 built the planner side — the planner
applies a `SecurityContext`, puts it in the plan and the cache key, and
fails closed — but nothing stored or resolved one.

Five questions decide what a safe implementation is:

1. **What stops an invalid rule from being saved?** A second validator
   would be a second definition of "valid" and would drift from the
   planner's.
2. **Who may read the policies, and when?** A stale read keeps a removed
   restriction in force, or delays a new one.
3. **What is "the policy version"?** ADR-0016 puts it in the plan hash. A
   counter needs a write on every change and can be forgotten.
4. **What happens when a publish removes a field a policy filters on?** The
   policy can no longer be applied. Refusing the user is safe; silently
   dropping the policy is not.
5. **Who is never restricted?** Someone must be able to fix a mistaken
   policy.

## Decision

### One table, one service, one resolver

- `data_policies` holds every rule: a kind (`row` or `column`), whom it
  applies to — a role, a single user, or everyone — and the rule: a field
  key with an operator and its bound value, or the list of hidden fields.
- `GovernanceService` owns them. Its `Resolve` is the only
  `SecurityResolver` the query service has, so run, validate, explain,
  export and public share links all resolve the same policies the same way.
- **Policies are read on every query and never cached.** One indexed read
  per plan is the price of a restriction taking effect on the next query and
  of a removed one disappearing just as fast. A read that fails is returned,
  not swallowed: the query is refused rather than planned without policies.

### Workspace administrators are never restricted

They author the policies and may change or remove any of them; a policy over
them would only be theatre. A policy naming the administrator role is
refused.

### A policy is saved only if the planner applies it

A row rule is checked by the planner itself: a probe query over the rule's
model with the rule attached. If the planner refuses the probe, the policy is
refused with the planner's own reason — an unknown field, a value that does
not fit, an operator that does not apply. There is no second definition of
"valid" to drift. A column policy's fields must exist in the published layer.
Because the check needs a published layer, a policy can only be defined for a
data source that has one.

Row policies take the operators of ADR-0010 — `eq`, `neq`, `in`, `lt`,
`lte`, `gt`, `gte`, `between`. Relative ranges are deliberately not
available: a stored "today" would change its meaning every day without
anyone editing it.

### The policy version is a fingerprint of the rules

The version in a plan is a hash of the principal's effective rules. Two
principals under the same rules share a version and a cache entry whoever
authored the rules or under which names; any change to a rule — a value, a
hidden field, a rule added, removed or disabled — is another version, so an
entry produced under the old rules can never be served again. No counter has
to be maintained and none can be forgotten.

### A policy the layer no longer supports fails closed, loudly

When a publish removes or retypes a field a policy names:

- the publish **succeeds** and its response lists the policies it broke, each
  with the planner's reason; the event is audited and logged;
- the governance list shows each one as `broken`;
- every query of a principal such a policy applies to is refused with
  `POLICY_BROKEN` (HTTP 500): a misconfiguration on the administrator's
  side, not a fault of the request. The message says what the user can do;
  the details name the field, the operator and the reason for whoever
  investigates the request id;
- **switching a broken policy off is always allowed** — that is the remedy —
  while switching one back on, or editing it into another rule the layer
  cannot apply, is refused.

### "What does this user see?"

`GET /datasources/{id}/policies/effective?user_id=…` resolves the policies
for one user exactly as a query would. An administrator can verify a policy
without signing in as its subject.

### Not implemented: attribute matching

ADR-0010 mentions an "attribute match" selector. The workspace has no user
attributes. When it gains them, the selector gains one field and the
applicability rule one clause; nothing else changes.

## Alternatives considered

- **A per-data-source revision counter in the cache key.** Rejected: it needs
  a write on every policy change and makes an edit to one person's policy
  invalidate everyone's cached results on that data source. The fingerprint
  changes only for the principals whose rules changed.
- **Caching policy lookups for a few seconds**, as workspace settings are.
  Rejected: settings are not security. A stale policy set can delay a new
  restriction; the cost avoided is one indexed read.
- **Blocking a publish that breaks a policy.** Rejected: it would let one
  stale policy hold the whole semantic layer hostage. Reporting is immediate
  and non-blocking, and the refusal is fail-closed.
- **Dropping a broken policy silently** so queries keep working. Rejected:
  that widens access. A refusal is visible; an omission is not.
- **Hiding a restricted field by omitting it from the result** instead of
  refusing the query. Rejected for an explicit request: a chart that quietly
  loses a column is a wrong chart. The field picker should not offer hidden
  fields in the first place; a request that names one is refused with
  `RESTRICTED_FIELD`.
- **A `400` for `POLICY_BROKEN`**, like every other planning code. Rejected:
  the request is well-formed and the requester can do nothing about it.
  A 500 is monitored; a 400 is the client's problem.

## Consequences

- A restriction is effective on the next query after it is saved, and a
  removal on the next query after that — on every path, including public
  share links, which run as their owner.
- The cache serves one entry per distinct rule set, not per user.
- An administrator who publishes a layer that breaks a policy learns it from
  the publish response, not from a user's error report.
- Every policy change is audited (`policy.create`, `policy.update`,
  `policy.delete`, `policy.broken`) and every query run under policies names
  the policy version in its audit event.
- The governance gate is checked by mutation: eighteen access-widening
  changes — a user policy that reaches a whole role, a disabled policy that
  still applies, a rule stored unchecked, a publish that hides what it
  broke — each must make a suite fail
  (`evidence/phase-12/governance-gate-check.txt`).
