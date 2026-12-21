# Lumen BI API image: static Go binary on Alpine, non-root, with a wget
# healthcheck against the in-container /healthz endpoint.
FROM golang:1.27.4-alpine AS build
# Networks that filter proxy.golang.org can override both via build args
# (compose reads GOPROXY/GOSUMDB from .env; see .env.example).
ARG GOPROXY=https://proxy.golang.org,direct
ARG GOSUMDB=sum.golang.org
ENV GOPROXY=${GOPROXY} \
    GOSUMDB=${GOSUMDB}
WORKDIR /src
# Build directly (not `go mod download`): go.mod carries pinned `tool`
# directives (sqlc, golangci-lint, air) whose dependency trees must never be
# fetched into the production image — `go build` downloads only what the
# server binary needs.
COPY go.mod go.sum ./
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /bin/lumen-api ./cmd/server

FROM alpine:3.22
RUN addgroup -g 10001 lumen && adduser -D -u 10001 -G lumen lumen \
    && apk add --no-cache wget
USER lumen
COPY --from=build /bin/lumen-api /usr/local/bin/lumen-api
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/lumen-api"]
