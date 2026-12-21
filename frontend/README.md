# Lumen BI SPA

React 19 + TypeScript (strict) + Vite + Tailwind CSS 4 + TanStack Query.

Dependencies are managed with **Bun** (`bun.lock` is the lockfile; the
production image builds on `oven/bun:1.5.0-alpine`).

- `bun install` — install exactly what `bun.lock` records
  (`--frozen-lockfile` in CI and the image).
- `bun run dev` — dev server on :5173, proxies `/api` to `localhost:8080`
  (same prefix-strip rule as Caddy in production).
- `bun run gen` — regenerate the typed API client from `../api/openapi.yaml`
  via Orval. Output (`src/api/generated`) is committed; CI fails on drift.
  Never edit generated files.
- `bun run lint` / `bun run typecheck` / `bun run test` / `bun run build`.

Rules: no `any` (ESLint-enforced), no hardcoded user-facing strings (i18n
keys from Phase 1), logical CSS properties only (RTL support).
