# Phase 1 infrastructure verification — 2026-12-21

## Stack (docker compose up -d, production compose)
- api: lumen-api image, healthy (healthz: {"status":"ok","version":"0.1.0"})
- postgres:18.7-alpine healthy | redis:8.2-alpine healthy (pinned from :8-alpine, spec §2.3)
- web: caddy 2.11.9 (pinned from :2-alpine) — SPA / + fallback 200, /api/* proxied
- demo-db (profile demo): shop dataset, lumen_reader SELECT ok (3000 orders), CREATE denied

## Network isolation (VER-I8)
- published: web 0.0.0.0:3000 only; api 8080 internal; postgres/redis no ports; demo-db 127.0.0.1:5434

## Bun migration (user's choice, completed coherently)
- frontend Dockerfile: oven/bun:1.5.0-alpine, bun install --frozen-lockfile — image builds (lumen-web 95.4MB)
- CI frontend+gen-drift jobs: oven-sh/setup-bun@v2 pinned 1.5.0, bun install --frozen-lockfile
- Makefile targets, frontend/README, docs/architecture.md updated npm→bun
- frontend/package-lock.json removed (git rm + .gitignore guard); bun.lock is the lockfile
- container gate (oven/bun:1.5.0-alpine = same toolchain as image/CI): see bun-gate.txt

## Image pins (spec §2.3 — explicit tags, no :latest)
  golang:1.27.4-alpine | node→oven/bun:1.5.0-alpine | caddy:2.11-alpine | postgres:18.7-alpine | redis:8.2-alpine | alpine:3.22
