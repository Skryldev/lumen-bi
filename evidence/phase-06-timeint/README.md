# Phase 6 remainder — Time Intelligence (Step T) — 2026-12-21

Closes the SEM-12 remainder the completion matrix listed: rolling windows and
the period-to-date ranges. (MoM/QoQ/YoY comparisons already existed — see the
baseline correction in `evidence/baseline/findings.md` D4.)

## What was added

Backend (`internal/domain/querying`):

- Named ranges: `month_to_date`, `quarter_to_date`, `year_to_date` —
  [period start, tomorrow). Distinct from `this_month`/`this_quarter`/
  `this_year`, which include the period's future days.
- Rolling windows: spec form `{"relative": "last_n_days", "n": 30}` (or
  `last_n_months`). Normalization canonicalizes to `last_n_days:30`, so the
  plan, the cache key and the corpus see one shape; day windows are
  day-aligned, month windows align to month boundaries so a comparison shift
  lands on whole months. Both include today.
- Length caps: 1..3650 days, 1..120 months — a rolling range cannot
  degenerate into a full-table scan; out-of-range `n` is refused with a
  typed `INVALID_SPEC` problem naming the cap (`reject-rolling-out-of-range`
  golden). Smuggled extra keys in the value object are refused.
- Comparisons compose: `previous_period` over a rolling window shifts the
  resolved bounds (tested); comparisons over period-to-date ranges work
  unchanged (they shift resolved bounds).

Contract: `api/openapi.yaml` documents the accepted relative names and the
rolling object form on the filter `value` (description-only change;
oapi-codegen + Orval regenerated — descriptions are emitted into generated
comments and the embedded spec blob).

Frontend (Explore builder):

- The `relative` operator is now offered in the filter editor with a range
  picker (12 named ranges + 2 rolling kinds); a rolling kind shows a Length
  input (validated 1..3650 / 1..120, add-button disabled while invalid).
- Rolling ranges round-trip through saved charts: `{relative, n}` ⇄
  `kind:n` editor text.
- Filter chips translate range names (en/fa), rolling ranges include the
  formatted length.
- i18n: +16 keys, en=fa=755 (parity gate green).

## Verification

- `timeint_test.go` (new): bounds for all period-to-date ranges (incl. the
  this_month vs month_to_date distinction), rolling bounds day-aligned and
  month-aligned, workspace-offset bounds (+03:30), canonicalization table,
  10 rejection cases (n missing/0/-5/fractional/bool/string/over-cap,
  extra key, fixed range with n), plan+compile+hash identity
  (object form ≡ canonical form), comparison-over-rolling bounds.
- Golden corpus: 6 new reviewed cases (mtd/qtd/ytd, last-n-days,
  last-n-months, the out-of-range rejection) — 70 cases total.
- Backend: build/vet/lint clean; full `go test ./...` incl. testcontainers
  integration — see `backend-gate.txt`.
- Frontend (Bun 1.5.0): typecheck, lint, 39/39 tests (4 new round-trip and
  summary tests), i18n parity 755=755.

NOT done here (unchanged scope): between/before/after date-range pickers in
the UI (Jalali-aware picker is a later step); browser sweep of the new
picker (network-blocked — see `evidence/phase-02-blocked-browser/`).
