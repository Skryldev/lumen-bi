# ADR-0019: NFR budgets adopted as release gates; SLO proposals measured before any claim

Date: 2026-12-21 · Status: accepted

## Context

The specification forbids inventing performance targets or claiming an SLO
without measurements, and asks for initial SLO proposals in an ADR, verified
afterwards against realistic workloads. The repository had no formal
non-functional requirements document; the gap report listed it as missing
from Phase 0.5.

## Decision

1. `docs/architecture/nfr.md` is the single NFR reference. Its requirements
   carry a status: **ENFORCED** (a gate or test fails today on violation) or
   **PROPOSAL** (adopted for release; measured in Phase 15 before any claim).
2. The shipped resource budgets (query complexity caps, timeouts, row cap,
   cache TTL, request size) are adopted as release gates — they are already
   enforced in code and tests, so they are ENFORCED.
3. Response-time/throughput targets (NFR-P20…P24, NFR-SC1) are PROPOSALs.
   Phase 15 must record benchmark methodology, environment and results under
   `evidence/`; only then may any of them be called an SLO. A PROPOSAL that
   Phase 15 disproves is renegotiated in a revised ADR, not silently dropped.
4. RPO/RTO remain PROPOSALs until the Phase 17 restore drill exercises the
   backup/restore procedure end to end.

## Consequences

- Marketing-style latency claims are impossible before evidence exists —
  the NFR file is the audit point.
- The Phase 15 definition of done includes a status flip: every PROPOSAL
  becomes VERIFIED (with evidence) or is renegotiated in the open.
