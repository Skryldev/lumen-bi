# syntax=docker/dockerfile:1.7

# ─────────────────────────────────────────────────────────────
# Stage 1: Build SPA with Bun
# ─────────────────────────────────────────────────────────────
FROM oven/bun:1.5.0-alpine AS spa

WORKDIR /app

# Copy only dependency manifests first to maximize layer caching
COPY frontend/package.json frontend/bun.lock* ./

# Install dependencies with frozen lockfile (reproducible builds)
RUN bun install --frozen-lockfile --production=false

# Copy source code
COPY frontend/ .

# Build the SPA
RUN bun run build

# ─────────────────────────────────────────────────────────────
# Stage 2: Serve with Caddy (reverse proxy + static files)
# ─────────────────────────────────────────────────────────────
FROM caddy:2.11-alpine AS runtime

# Copy Caddy config
COPY deploy/Caddyfile /etc/caddy/Caddyfile

# Copy built SPA assets
COPY --from=spa /app/dist /srv

EXPOSE 80

# Caddy's default entrypoint runs `caddy run --config /etc/caddy/Caddyfile`
