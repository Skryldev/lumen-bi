# Step O.2 — internal metrics — 2026-12-22

Spec §17.3 / NFR-O5: metric instrumentation exists in-process and is exposed
through a controlled endpoint; Prometheus integration is optional.

## What was built

- `ports.Telemetry` (Inc/Observe, nil = not instrumented — instrumentation
  can never break a request) and `adapters/telemetry.Collector`: an
  in-process, concurrency-safe store rendering the Prometheus text
  exposition format (counters, histograms with cumulative buckets,
  deterministic output, escaped label values).
- Instrumentation:
  - HTTP middleware: `http_requests_total{method,route,status}`,
    `http_errors_total` (5xx),
    `http_request_duration_seconds{method,route}` — route **templates**
    (chi patterns) only; concrete paths and identifiers never become
    labels, so cardinality is bounded by construction.
  - Query pipeline (inside the audit hook every outcome passes):
    `query_executions_total{status}`, `query_duration_seconds{status}` —
    status collapsed to a bounded class (ok | cache_hit |
    rejected:<plan-code> | error); free-form error text never becomes a
    label.
  - Authentication: `auth_failures_total{reason}` on 401/403 in the strict
    auth middleware.
- `GET /api/admin/metrics` (contract + strict handler): renders the
  collector; admin-only via `GetAdminMetrics: authz.UserManage` in the
  capability map. Contract-first: OpenAPI extended, oapi-codegen + Orval
  regenerated.

## Verification

- Collector unit tests: aggregation, bucket/sum/count rendering, label
  escaping, deterministic output, concurrent use (16 goroutines × 100
  increments, no lost updates).
- Middleware test: three concrete chart ids collapse to one route template
  with count 3; 5xx lands in http_errors_total; latency observed.
- Integration: `TestAdminMetricsGate` through the real stack — anonymous
  401, editor 403, admin 200 text/plain whose body contains
  `http_requests_total` with the route template of the very request and the
  counted `auth_failures_total{reason="unauthorized"}` from the anonymous
  attempt.
- Full gate + live stack: see `backend-gate.txt` and `live-metrics.txt`
  (smoke-driven workload, then the metrics document).

## Tests added

- `adapters/telemetry/telemetry_test.go` (5)
- `adapters/http/metrics_test.go` (middleware route-template behavior)
- `adapters/http/metrics_gate_test.go` (authorization gate + document)
