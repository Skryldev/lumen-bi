SHELL := /bin/bash
COMPOSE := docker compose

.DEFAULT_GOAL := help
.PHONY: help up down logs ps dev dev-down backend-dev web-dev test lint fmt gen gen-check seed-demo clean verify test-integration test-e2e test-roles test-governance test-security bench migrate backup restore smoke

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

up: ## Build & start the full production stack (web on http://localhost:3000)
	$(COMPOSE) up -d --build

down: ## Stop the production stack
	$(COMPOSE) down

logs: ## Follow stack logs
	$(COMPOSE) logs -f

ps: ## Show stack service status
	$(COMPOSE) ps

dev: ## Start dev databases (Postgres 127.0.0.1:5433, Redis 127.0.0.1:6380)
	$(COMPOSE) -f docker-compose.dev.yml up -d
	@echo "Databases up. Then run:  make backend-dev   (terminal 1)   make web-dev   (terminal 2)"

dev-down: ## Stop dev databases
	$(COMPOSE) -f docker-compose.dev.yml down

backend-dev: ## Run the API natively with hot reload (air)
	cd backend && go tool air

web-dev: ## Run the Vite dev server
	cd frontend && npm run dev

test: ## Run all backend and frontend tests
	cd backend && go test ./...
	cd frontend && npm run test

lint: ## Run golangci-lint and ESLint
	cd backend && go tool golangci-lint run
	cd frontend && npm run lint

fmt: ## Format backend Go code
	cd backend && gofmt -w . && go tool golangci-lint fmt

gen: ## Regenerate all generated code (oapi-codegen + sqlc + orval)
	cd backend && go tool oapi-codegen -config oapi-codegen.yaml ../api/openapi.yaml
	cd backend && go tool sqlc generate
	cd frontend && npm run gen

gen-check: ## Fail if generated code drifted from the spec (CI gate)
	$(MAKE) gen
	git diff --exit-code -- backend/internal/adapters frontend/src/api/generated && echo "generated code in sync"

verify: ## Full verification: build, vet, lint, tests, i18n parity, arch rules
	cd backend && go build ./... && go vet ./... && go tool golangci-lint run && go test ./...
	cd frontend && npm run typecheck && npm run lint && npm run test && npm run build
	node frontend/scripts/check-i18n.mjs

test-integration: ## Backend integration tests (testcontainers: real Postgres + Redis; requires Docker)
	cd backend && go test ./internal/adapters/http/ -v

test-e2e: ## Browser E2E verification against the live stack (requires stack + chrome container)
	cd frontend && CHROME_CDP_URL=$${CHROME_CDP_URL:-http://127.0.0.1:9222} node scripts/a11y-check.mjs

test-roles: ## Browser journey: editor and viewer use Explore end to end (needs stack + chrome container)
	cd frontend && set -a && source $${E2E_ROLES_ENV:-.env.e2e-roles} && set +a && CHROME_CDP_URL=$${CHROME_CDP_URL:-http://127.0.0.1:9222} node scripts/e2e-roles.mjs

test-governance: ## Browser journey: the admin authors a policy in the governance screen (needs stack + chrome container)
	cd frontend && set -a && source .env.e2e-admin 2>/dev/null || true && set +a && 	E2E_EMAIL=$${E2E_EMAIL:-$${SMOKE_EMAIL}} E2E_PASSWORD=$${E2E_PASSWORD:-$${SMOKE_PASSWORD}} 	CHROME_CDP_URL=$${CHROME_CDP_URL:-http://127.0.0.1:9222} node scripts/e2e-governance.mjs

test-security: ## Run the security corpus (guard, injection, boundary tests)
	cd backend && go test ./internal/domain/datasource/ ./internal/domain/querying/ ./internal/domain/metrics/ ./internal/adapters/http/ -v

bench: ## Run backend benchmarks and write output to evidence/
	mkdir -p evidence/bench
	cd backend && go test -bench=. -benchmem -run=NONE ./internal/domain/... | tee ../evidence/bench/bench-$$(date +%Y%m%d-%H%M%S).txt

migrate: ## Apply database migrations via the running API container
	$(COMPOSE) exec api /usr/local/bin/lumen-api --migrate-only 2>/dev/null || echo "migrations apply automatically on API start"

backup: ## Dump the metadata database to backups/
	@mkdir -p backups
	@source .env 2>/dev/null || true; \
	$(COMPOSE) exec -T postgres sh -c "pg_dump -U $${POSTGRES_USER:-lumen} $${POSTGRES_DB:-lumen}" | gzip > backups/lumen-meta-$$(date +%Y%m%d-%H%M%S).sql.gz && echo "backup written to backups/"

restore: ## Restore the newest backup from backups/ (BACKUP_FILE=<path> make restore)
	@test -n "$(BACKUP_FILE)" && test -f "$(BACKUP_FILE)" || { echo "usage: BACKUP_FILE=backups/lumen-meta-...sql.gz make restore"; exit 1; }; \
	gunzip -c "$(BACKUP_FILE)" | $(COMPOSE) exec -T postgres sh -c "psql -U $${POSTGRES_USER:-lumen} $${POSTGRES_DB:-lumen}"

smoke: ## Self-contained end-to-end smoke test against the running stack
	bash deploy/scripts/smoke.sh

seed-demo: ## Load the demo dataset (demo compose profile; available from Phase 3)
	@echo "demo seed ships in Phase 3 — docker compose --profile demo up"

clean: ## Remove build artifacts
	rm -rf frontend/dist backend/bin
