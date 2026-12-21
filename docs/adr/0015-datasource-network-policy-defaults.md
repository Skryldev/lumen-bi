# ADR-0015: Data-source network policy defaults for self-hosted deployments

- Status: accepted
- Date: 2026-12-18
- Deciders: Principal engineer

This ADR also closes the remaining-deviations list: the HTTP router choice
is ADR-0004 and the package layout is ADR-0008; neither needs a new ADR.

## Context

The V2 SSRF defenses (§6.3) exist: every data-source connection is resolved
and every resolved address is classified. The gap report flagged the
default-allow for private ranges as a deviation without a decision.

Writing the decision down and checking each claim against the code found
three places where the code did not do what its comments said:

1. **DNS rebinding was closed only for IP literals.** The guard returned a
   pinned address only when the host was a literal IP. For a hostname it
   validated the resolved addresses and the driver then resolved the name
   *again* at dial time — exactly the validation-to-dial window the guard
   exists to remove.
2. **`AllowedHosts` did nothing.** The "allowlisted" branch ran the same
   checks as the normal path.
3. **Connection strings were built by concatenation.** A password
   containing `/`, `?` or `#` made the DSN unparseable or was truncated,
   so such data sources could never connect.

## Decision

The runtime policy comes from configuration, with these defaults:

| Setting | Env var | Default | Notes |
|---|---|---|---|
| Allow private ranges | `DATASOURCE_ALLOW_PRIVATE_RANGES` | `true` | RFC1918 / unique-local |
| Allow loopback | `DATASOURCE_ALLOW_LOOPBACK` | `true` in development, `false` otherwise | 127/8, ::1 |
| Allowed ports | `DATASOURCE_ALLOWED_PORTS` | `5432` | Denies Redis, admin ports and internal HTTP services by default |
| Allowed hosts | `DATASOURCE_ALLOWED_HOSTS` | none (no gate) | See below |
| Link-local | — | **always denied** | Not configurable |

Rationale for allowing private ranges by default: the product's purpose is
to query internal databases, which are almost always on private networks.
Denying them by default would make a fresh install unable to connect to
anything. The residual SSRF surface needs an administrator — configuring or
testing a data source requires the admin role (ADR-0013) — and the port
allowlist blocks the common internal targets.

### What the guard now guarantees

- **Every connection dials validated addresses.** `ValidateConnection`
  returns the addresses it approved, for hostnames and literals alike, and
  the driver builds the connection from exactly those addresses. A DNS
  change after validation cannot redirect the dial.
- **TLS identity is preserved.** The connection dials addresses, but SNI
  and certificate verification use the configured hostname.
- **Pinned pools are re-validated every 5 minutes.** Pinning trades
  DNS-following for safety; the TTL bounds how long a moved database can
  stay unreachable.
- **`AllowedHosts` has defined semantics.** When non-empty, only listed
  hosts may be used. A listed host is exempt from the private-range rule
  only — never from the link-local denial, the loopback rule or the port
  allowlist.
- **Connection strings cannot be broken or injected by credentials.** They
  are built in libpq keyword/value form with per-value quoting, and the
  behaviour is asserted through pgx's own parser.

## Hardening guidance

For an internet-facing or restricted deployment:

- set `DATASOURCE_ALLOWED_HOSTS` to the exact database hostnames — this
  gates every other host, and the listed hosts may live on private
  networks; and/or
- set `DATASOURCE_ALLOW_PRIVATE_RANGES=false`, which denies private
  addresses for every host that is not on the allowlist.

These belong in the operations guide (Phase 16).

## Evidence

- `internal/domain/datasource`: guard tests (pinning, allowlist gate and
  exemptions, link-local, ports), DSN quoting and injection tests.
- `internal/adapters/pgdriver`: pinned multi-address config, SNI
  preservation, parser-level injection and password round-trip tests.
- Integration suite connects through the pinned path (testcontainers).

## Consequences

- Deviations from the V2 text are all covered by ADRs: 0002 (amended by
  0012), 0004, 0008, 0013, 0014 and this one.
- A database that changes address is followed within 5 minutes instead of
  on every new connection.
