# Phase 2 browser-sweep verification — BLOCKED (environment), 2026-12-21

The Phase 2 DoD asks for the style guide in both languages and both themes
and an accessible, responsive navigation. The implementation is complete and
partially verified; the browser-based sweeps cannot run **on this machine,
today**, for environmental reasons:

- Docker registry policy denies third-party browser images
  (`chromedp/chrome-headless-shell` manifest HEAD → 403 RBAC; same for
  `zenika/alpine-chrome`) while first-party images (postgres, redis, caddy,
  alpine, oven/bun) pull fine.
- Playwright's browser CDN is unreachable (`bunx playwright install
  chromium` → Download failure).
- The host has no Chromium/Chrome/Firefox, `chromium-browser` in Ubuntu apt
  is a snap stub, and passwordless sudo is unavailable.

What IS verified without a browser (this machine):

- Styleguide axe accessibility in jsdom (LTR/light): vitest
  `styleguide.a11y.test.tsx` — 5 tests, green in every gate run.
- i18n parity en=fa (now 755=755) — `scripts/check-i18n.mjs` gate.
- Theme tokens, RTL logical properties, sidebar behavior: code inspection +
  component/unit tests (ui store, shortcuts).

What stays NOT_VERIFIED until a browser is available (any one of):

- `scripts/verify-styleguide.mjs` (4 combos: en/fa × light/dark on the live
  SPA) — needs any Chromium reachable via CHROME_PATH or CHROME_CDP_URL.
- `scripts/a11y-check.mjs` (authenticated axe sweep, 10 screens) — same,
  plus stack + credentials.
- Editor/viewer browser journeys (`e2e-roles.mjs`, `e2e-governance.mjs`).

Classification: BLOCKED (environment) — not deferred, not complete. When a
browser becomes available (for example the operator starts their usual
chrome container, or the registry policy allows browser images), run:

    # from frontend/, against a stack with an admin account
    BASE_URL=http://localhost:3100 CHROME_PATH=<chromium> node scripts/verify-styleguide.mjs
    BASE_URL=http://localhost:3100 CHROME_CDP_URL=http://127.0.0.1:9222 \
      E2E_EMAIL=… E2E_PASSWORD=… node scripts/a11y-check.mjs

An isolated verify stack for this purpose is already defined:
`docker compose -p lumen-verify --profile demo up -d` with `WEB_PORT=3100`
(fresh volumes; own admin via the setup wizard).
