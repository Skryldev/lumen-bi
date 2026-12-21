# Lumen BI SPA

React 19 + TypeScript (strict) + Vite + Tailwind CSS 4 + TanStack Query.

- `npm run dev` — dev server on :5173, proxies `/api` to `localhost:8080`
  (same prefix-strip rule as Caddy in production).
- `npm run gen` — regenerate the typed API client from `../api/openapi.yaml`
  via Orval. Output (`src/api/generated`) is committed; CI fails on drift.
  Never edit generated files.
- `npm run lint` / `npm run typecheck` / `npm run test` / `npm run build`.

Rules: no `any` (ESLint-enforced), no hardcoded user-facing strings (i18n
keys from Phase 1), logical CSS properties only (RTL support).
