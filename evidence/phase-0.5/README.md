# Phase 0.5 — Product & Architecture Validation — 2026-12-21

Deliverable → artifact mapping (spec §21 Phase 0.5):

| Deliverable | Artifact | State |
|---|---|---|
| Architecture diagrams | `docs/architecture/diagrams.md` (system context, hexagonal layering, query pipeline sequence, lineage graph) | NEW — this phase |
| Domain model diagrams | `docs/architecture/diagrams.md` §4 (ER model, schema-verified against migrations 00002/00009: single role enum, policy subject shape) | NEW — this phase |
| Authorization matrix | ADR-0013 + `TestDecideFullMatrix` / `TestResourcePolicyMatrix` (10 resources × actions × 3 roles × ownership, deny-by-default) | EXISTING, exhaustively tested |
| Query execution specification | `docs/architecture.md` request-flow section + ADR-0014/0016 | EXISTING |
| Security threat model | `docs/security.md` | EXISTING |
| NFR specification | `docs/architecture/nfr.md` + ADR-0019 (ENFORCED vs PROPOSAL statuses; performance proposals measured in Phase 15) | NEW — this phase |
| ADRs | ADR-0001…0019; every V2 deviation has an ADR (gap report table) | EXISTING + 0019 |

Ambiguity checklist (spec §21 Phase 0.5) — resolved by:

- Domain model / semantic architecture → ADR-0009, diagrams §4
- Metric Registry → ADR-0009
- Authorization model → ADR-0013
- RLS / column security → ADR-0010, ADR-0017
- Query pipeline → ADR-0014 (amended by ADR-0016)
- Cache security → ADR-0007 + plan-hash identity (ADR-0016)
- Database connection security → ADR-0015
- API boundaries → ADR-0002 + ADR-0012 (OpenAPI 3.1)
- Performance budgets → nfr.md + ADR-0019
- Migration strategy → goose embedded, advisory-locked, round-trip tested
- Operational assumptions → documented; full ops guides remain Phase 16
- PDF architecture decision → deliberately open, scheduled with Step X
  (exports) in implementation-plan.md; ADR to be written with the work

DoD: all critical architectural ambiguities are resolved and documented.
Nothing in this phase changed runtime code.
