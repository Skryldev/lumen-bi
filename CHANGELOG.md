# Changelog

## 0.1.0 (MVP)

Initial release.

### Added
- Email/password auth with JWT + rotating refresh tokens, RBAC
  (admin/editor/viewer), audit log with CSV export
- PostgreSQL data sources: encrypted credentials, connection test with
  read-only warnings, schema introspection with snapshots + diff
- Semantic layer: draft generation from snapshots, bilingual labels,
  derived measures (safe expression DSL), join graph with fan-out guard,
  publish/versioning
- Query engine: QuerySpec -> parameterized SQL (identifier whitelisting,
  bound values), READ ONLY execution with timeouts and row caps, Redis
  caching with singleflight, full audit coverage
- Explore builder with 8 visualization types (Apache ECharts), sentence
  chips, auto-recommendation, save/update charts
- Dashboards: react-grid-layout canvas, text cards, global filters,
  cross-filtering with chips, ETag optimistic locking, duplicate, full-screen
- Sharing: public links (hashed 256-bit tokens, expiry, revoke, rate
  limited), public viewer with the same filters
- Exports: CSV streaming (formula-injection sanitized). PNG and PDF export
  are not implemented yet — see the repository assessment gap list.
- Bilingual UI (English LTR / Persian RTL), Jalali dates, dark/light/system
  themes, keyboard shortcuts, WCAG AA focus
- Docker Compose deployment with demo dataset profile
