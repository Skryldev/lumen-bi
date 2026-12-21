# Lumen BI web image: builds the SPA, serves it with Caddy which also proxies
# /api to the api service. Build context is the repository root.
FROM node:22-alpine AS spa
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ .
RUN npm run build

FROM caddy:2-alpine
COPY deploy/Caddyfile /etc/caddy/Caddyfile
COPY --from=spa /app/dist /srv
EXPOSE 80
