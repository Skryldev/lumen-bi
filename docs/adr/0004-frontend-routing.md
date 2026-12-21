# ADR-0004: Frontend routing — React Router v7 in library mode

- Status: accepted
- Date: 2026-12-11
- Deciders: Principal engineer

## Context

The master spec allows "TanStack Router (or React Router v6; pick one and
document)". The SPA needs: public routes (login, setup, share/embed),
authenticated routes with a layout shell, and lazy segment loading.

## Decision

**React Router v7 in library mode** (`react-router-dom` package): the
declarative API is the v6 API the spec describes — `BrowserRouter`,
`Routes`, `Route`, hooks — while receiving ongoing maintenance. Data APIs
(loaders/actions) are not used; data fetching stays in TanStack Query.

## Consequences

- No loader/action duplication of server state; Query owns cache, Router owns
  URL.
- Route-based code splitting via `React.lazy` in Phase 9.
- If a future framework-mode feature is wanted, migration is additive.
