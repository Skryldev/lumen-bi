# Lumen BI

Self-hosted business intelligence: connect a PostgreSQL database, explore data
through a governed semantic layer, build charts and dashboards, share them —
no AI, no external API keys, no raw SQL for end users.

Bilingual UI (English LTR / Persian RTL with Jalali dates), dark/light themes,
public share links, CSV export, Redis-backed query cache. PNG and PDF export
are on the roadmap and not built yet.

## Quickstart (production, Docker)

```bash
cp .env.example .env
# Fill secrets:
#   APP_MASTER_KEY:     openssl rand -base64 32
#   POSTGRES_PASSWORD:  your own strong password
docker compose up -d --build        # or: make up
```

Open **http://localhost:3000** — the Setup Wizard creates the first Admin
account (there are no default credentials).

### Explore in 2 minutes with demo data

```bash
docker compose --profile demo up -d   # demo dataset ships from Phase 3
```

## Development

```bash
make dev          # Postgres (127.0.0.1:5433) + Redis (127.0.0.1:6380)
make backend-dev  # API with hot reload on :8080 (terminal 1)
make web-dev      # Vite dev server on :5173 (terminal 2)
```

The Vite server proxies `/api` to the API with the same prefix-stripping rule
Caddy uses in production, so frontend code speaks one URL scheme everywhere.

### Common tasks

| Task | Command |
| --- | --- |
| Regenerate OpenAPI/sqlc/Orval outputs | `make gen` |
| Check generated code drift | `make gen-check` |
| Run all tests | `make test` |
| Lint backend + frontend | `make lint` |
| Format Go code | `make fmt` |
| Full gate: build, vet, lint, tests, i18n parity, arch rules | `make verify` |
| Integration tests (testcontainers; needs Docker) | `make test-integration` |
| End-to-end smoke against a running stack | `SMOKE_PASSWORD=… make smoke` |
| Accessibility sweep (7 screens; needs the chrome container) | `E2E_EMAIL=… E2E_PASSWORD=… make test-e2e` |

The smoke test and the browser scripts take their account from the
environment and refuse to run without it. The accessibility sweep fails
hard when sign-in does not succeed, so it cannot report a pass over the
login screen.

## Repository layout

```
api/openapi.yaml        API contract — single source of truth (OpenAPI 3.1)
backend/                Go API (chi, hexagonal: domain → app → ports → adapters)
frontend/               React 19 SPA (Vite, Tailwind, TanStack Query, ECharts)
deploy/                 Caddyfile, deployment assets, demo seed
docs/                   ADRs, architecture, security, user guide
migrations (backend/)   goose SQL migrations, applied automatically on boot
```

## Backup & restore (metadata DB)

```bash
# Backup
docker compose exec postgres pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB" | gzip > lumen-meta-backup.sql.gz

# Restore into a fresh volume
gunzip -c lumen-meta-backup.sql.gz | docker compose exec -T postgres psql -U "$POSTGRES_USER" "$POSTGRES_DB"
```

Customer databases are backed up with your own Postgres tooling — Lumen
stores only encrypted connection credentials and the semantic layer.

## Security model (short version)

- End users never write SQL; the backend plans a structured `QuerySpec`
  against the published semantic model and compiles parameterized SQL. A
  query that depends on an unstated choice — two equally short join paths,
  a sum across a one-to-many relationship — is refused with an explanation,
  never guessed.
- Every path to customer data — run, validate, explain, CSV export and
  public share links — goes through one planning gate (`POST /api/query/explain`
  shows the plan and the SQL it compiles to). Row and column policies are
  applied there; authoring them is Phase 12 and not shipped yet.
- Customer-DB credentials are encrypted (AES-256-GCM) with `APP_MASTER_KEY`
  and never leave the server unmasked.
- Queries run in `READ ONLY` transactions with statement timeouts, a hard
  row limit and a configurable complexity budget.
- Share links are random 256-bit tokens, stored hashed, revocable, and can
  only execute queries belonging to the shared dashboard — as the dashboard's
  owner, so that owner's policies apply.

See `docs/security.md` for the full model and `docs/adr/` for decisions.

## License

Not yet chosen — `LICENSE` holds a placeholder. Choosing the license is the
repository owner's decision and is required before any distribution.
