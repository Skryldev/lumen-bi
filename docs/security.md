# Lumen BI — Security Model

## Threat model

Self-hosted deployment; the attacker may be an authenticated low-privileged
user, an anonymous visitor of a share link, or anyone with network access to
the metadata database. We defend data (customer-DB contents and credentials)
and integrity (no unauthorized writes).

## Core invariants

1. **Users never write SQL.** The client sends a structured QuerySpec; the
   server compiles parameterized SQL against a published, governed semantic
   layer. There is no endpoint that accepts SQL text. The request shape is
   closed: a spec is parsed from the bytes as received and an unknown field
   is rejected, so a client can neither add a field nor supply a policy. One
   planning gate serves every path to customer data — run, validate, explain,
   export and public share links (ADR-0016).
2. **Identifier whitelisting.** Every table and column in compiled SQL comes
   from the semantic layer, validated character-by-character and quoted —
   once when the plan is built and again in the compiler. Values are always
   bound parameters — user input never enters SQL text. A join path is never
   guessed: two equally short paths are an error that lists them
   (`AMBIGUOUS_JOIN_PATH`), and an explicit path must exist.
3. **Row and column policies** (RLS/CLS, ADR-0010, ADR-0017) are
   admin-authored per data source and applied by the planner from a security
   context resolved server-side for every query — never cached, so a
   restriction is effective on the next query and a removal just as fast.
   Policy predicates are AND-ed before aggregation, are part of the plan and
   therefore of the cache key, and can never be weakened by a client filter.
   A hidden field is refused wherever it is named — selected, filtered,
   sorted, inside a derived measure, exported, or saved in a chart — with
   `403 RESTRICTED_FIELD`. The same gate serves run, validate, explain,
   export and public share links, so a policy cannot be bypassed by choosing
   another path. In detail:
   - **Who.** A policy applies to a role, to one user, or to everyone who is
     not a workspace administrator. Administrators are never restricted.
   - **Saved only if the planner applies it.** A row rule is checked by
     planning a probe query with the rule attached; there is no second
     definition of "valid" (`evidence/phase-12/integration-governance.txt`).
   - **Fails closed.** A policy that cannot be applied — the layer changed
     under it, a value no longer fits — refuses the query with
     `500 POLICY_BROKEN`; the user is told what to do, the details name the
     rule. A policy store that cannot be read refuses it too. Access is
     never widened by a failure.
   - **A publish that breaks a policy says so.** The publish response lists
     the policies it left inapplicable; switching one off is always allowed.
   - **Version.** The plan carries a fingerprint of the principal's effective
     rules; any change to a rule is a new cache key.
   The admin API is shipped; the governance screen is in progress. Both the
   gate (`evidence/phase-07/policy-gate-check.txt`) and the resolution of
   stored policies (`evidence/phase-12/governance-gate-check.txt`) are
   checked by mutation.
4. **Read-only enforcement (defense in depth):**
   a. deployment guidance: connect with a read-only role (connection test
      warns when the role can write);
   b. every query runs inside `BEGIN READ ONLY`;
   c. `SET LOCAL statement_timeout / lock_timeout /
      idle_in_transaction_session_timeout`;
   d. hard row cap (default 10,000) with truncation flag;
   e. a complexity budget checked before any SQL exists: joins, filters,
      group-bys, measures, sorts, the row limit and a weighted point total.
      Each setting resolves from the default, the environment
      (`QUERY_MAX_*`) and the stored administrator setting, in that order;
      zero is a real limit. A query over budget is `BUDGET_EXCEEDED` with the
      dimension, the current value and the limit;
   f. a sum across a one-to-many relationship would count rows twice: the
      planner refuses it (`FAN_OUT_AGGREGATE`) rather than return a wrong
      number. Only `COUNT(DISTINCT …)` is exact across such a hop.
5. **Credential protection.** Data-source passwords are encrypted at rest with
   AES-256-GCM under APP_MASTER_KEY (32 bytes, base64, env). Ciphertexts are
   AAD-bound to the row. Master key missing/invalid refuses boot in
   production; development generates an ephemeral key with a loud warning.
   Secrets are never logged and never returned by the API (masked payloads).
6. **Auth.** argon2id (OWASP parameters); JWT access tokens (15 min, HS256,
   alg-pinned) + rotating refresh tokens (7 d, HttpOnly SameSite=Strict
   cookie scoped to /api/auth, stored hashed, family revocation on reuse);
   login rate limiting per IP and per email; constant-time comparisons;
   password policy (length + classes); logout-all.
7. **Share links.** 256-bit random tokens, stored hashed, optional expiry,
   revocable. The public boundary exposes ONLY the linked dashboard and its
   own card queries — the caller cannot inject a spec. A filter override can
   only narrow a card's query: it replaces the value of a filter on the same
   field, or adds an equality (or `IN`, for a list) filter on a field of the
   published layer; a field the layer does not know is refused, and no
   override can remove a filter. **A share link runs its queries as the
   dashboard's owner**, so the owner's row and column policies apply to what
   the link exposes, and every execution is audited against the owner and the
   link. Per-token rate limit; every access audited.
8. **Authorization.** One resource-level policy function,
   `authz.Decide(resource, action, actor, ownership)`, deny-by-default for
   every role including admin on unknown resources or actions (ADR-0013).
   - admin: everything;
   - editor: view the data catalog; create charts, dashboards and saved
     views; edit and delete their own; manage share links of their own
     dashboards; run queries and exports;
   - viewer: view the data catalog and their own or workspace-shared
     content; run queries and exports.
   Workspace visibility is read-sharing only. Catalog reads (data-source
   list, published semantic layer) are open to every role and redacted for
   non-admins: no connection details, no last error. Enforced in middleware
   per operation and re-checked in services. Last-admin protection prevents
   lockouts.
9. **SSRF defenses on data-source connections (ADR-0015).** Every
   connection target is resolved and every resolved address is classified
   before any dial; the driver then dials exactly the validated addresses,
   so a DNS change between validation and connect (rebinding) cannot
   redirect it. TLS keeps the configured hostname for SNI and certificate
   verification. Link-local addresses (cloud metadata) are always denied.
   Ports are allowlisted (default 5432 only). `DATASOURCE_ALLOWED_HOSTS`,
   when set, gates which hosts may be used at all; a listed host may live on
   a private network but is never exempt from the link-local denial.
   Connection strings are built with per-value quoting, so credentials
   cannot alter the target.
10. **Audit log.** Append-only audit_events: auth lifecycle (login, failures,
   refresh, refresh_reuse, logout, password changes), user CRUD, data-source
   CRUD/test/introspect, semantic CRUD/publish, dashboard/chart CRUD, share
   create/access/revoke, and every executed, cached or rejected query (spec
   hash, duration, rows, cache hit, status with the planning code), each
   explain, and every settings change. Admin UI with filters and CSV export.
11. **Transport hardening.** CORS allowlist, security headers
    (nosniff, referrer-policy, frame-options), request body limit (2 MiB),
    request IDs on every response, panic recovery without stack leakage,
    pagination everywhere, no internals in error envelopes. A rejected
    QuerySpec carries a stable planning code and structured details
    (`AMBIGUOUS_JOIN_PATH` with the candidates, `BUDGET_EXCEEDED` with the
    figures); an internal failure — database, settings, decryption — is a
    generic 500 whose cause is logged and never sent. Only the executor's
    scrubbed messages (timeout, read-only, missing object) reach a client.
12. **Public viewer isolation.** The public payload contains no owner ids,
    workspace metadata, or server-side fields beyond layout/cards/settings.
13. **Export safety.** CSV cells are RFC 4180 quoted and text values that
    could be read as a spreadsheet formula (`= + - @`, optionally after
    whitespace) are prefixed with a quote, so exported data cannot execute
    as a formula on open (OWASP CSV injection).

## Deployment checklist

- Generate unique secrets: `APP_MASTER_KEY` and `APP_JWT_SECRET`
  (`openssl rand -base64 32` each).
- Use a dedicated read-only Postgres role for every connected database.
- Put TLS in front of Caddy (out of MVP scope; Caddy is TLS-capable).
- Restrict network access to postgres/redis (compose default network).
- Set `QUERY_CACHE_TTL_SECONDS` per your freshness requirements.
- For an internet-facing or restricted deployment, narrow the data-source
  network policy: `DATASOURCE_ALLOWED_HOSTS=<exact database hostnames>`
  and/or `DATASOURCE_ALLOW_PRIVATE_RANGES=false`. Private ranges are
  allowed by default because the product's purpose is internal databases
  (ADR-0015).
- Browser verification scripts take the test account from the environment
  (`E2E_EMAIL`, `E2E_PASSWORD`); the smoke test uses `SMOKE_EMAIL` /
  `SMOKE_PASSWORD`. No working password belongs in the repository.

## Known limitations (MVP)

- No TLS termination in the shipped Caddyfile (documented; extend it).
- Redis has no password by default in the compose file (internal network).
- Statement timeout is 30 s fixed (env-tunable later).
- Row and column policies can be authored through the admin API
  (`/api/datasources/{id}/policies`, ADR-0017); the governance screen is in
  progress. A policy cannot match on user attributes: the workspace has none.
- A model related to itself is not traversed (self-joins are reported as
  unsupported).
