# ADR-0005: Security defaults — master key enforcement, ephemeral dev key

- Status: accepted
- Date: 2026-12-11
- Deciders: Principal engineer

## Context

Data-source credentials are encrypted at rest with AES-256-GCM under
`APP_MASTER_KEY`. The spec requires the app to refuse boot on a missing or
invalid key. Friction for developers running `make dev` must not weaken the
production guarantee.

## Decision

- `APP_ENV=production` (the compose stack): missing/malformed
  `APP_MASTER_KEY` → the API refuses to boot with instructions.
- `APP_ENV=development` (native dev runs): a missing key yields an
  **ephemeral** key generated at boot, with a loud warning log. Encrypted
  secrets written under an ephemeral key are unreadable after restart —
  acceptable in dev, forbidden in prod.

Config validation lives in `internal/config` and is unit-tested (wrong
length, bad base64, missing-in-prod).

## Consequences

- First-run UX in dev is zero-config; prod cannot silently run without the
  key.
- If a dev database holds secrets encrypted under an older ephemeral key,
  reconnecting the data source fixes it; error messages say so explicitly.
