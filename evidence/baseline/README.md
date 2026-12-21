# Phase 0 Baseline Evidence — 2026-12-21

Produced from one working tree, uncommitted after a history reset (see
`repository-assessment.md` §History). Prior evidence directories referenced by
the gap report (`evidence/baseline-v2/`, `evidence/step-a-adrs/`,
`evidence/phase-07/`, `evidence/phase-12/`) were lost in the reset; every
claim in those reports is treated as NOT_VERIFIED until re-run here.

## Files

- `toolchain.txt` — installed tool versions and availability
- `backend-build-vet.txt` — `go vet ./...` (empty output = clean; exit recorded in the run log below)
- `backend-lint.txt` — `go tool golangci-lint run` — "0 issues."
- `backend-tests.txt` — final `go test ./...` (unit + testcontainers integration), all green
- `frontend-gate.txt` — typecheck, eslint, vitest, vite build, i18n parity
- `gen-drift.txt` — oapi-codegen + sqlc + orval regenerated; zero drift
- `findings.md` — defects found during baseline inspection and their fixes

## Gate summary (2026-12-21)

| Gate | Result |
| --- | --- |
| go build ./... | PASS |
| go vet ./... | PASS (exit 0) |
| golangci-lint run | PASS — 0 issues |
| go test ./... (incl. integration) | PASS — after fixing D5 (flaky container-wait race) |
| Frontend typecheck / lint / test / build / i18n | PASS — 35 tests, en=fa=739 |
| Generated-code drift | PASS — zero diff |

## Environment

- OS: Ubuntu 26.04 (kernel 7.0.0-38-generic), x86_64
- Go: 1.27.5 compiler (go.mod pins `go 1.27.4`; patch-level drift, toolchain
  directive not enforced locally — CI pins 1.27.4)
- Node: 22.24.0 (installed locally at ~/tools; Dockerfile uses node:22-alpine)
- Docker Engine 29.9.1, Compose v5.6.0
- GOPROXY: the machine default (`package-mirror.liara.ir`) intermittently
  fails DNS; verification used `GOPROXY=https://proxy.golang.org,direct`
  (env override only; the compose build already defaults to proxy.golang.org)
