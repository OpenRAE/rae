---
id: EXP-720
title: "Canonical Run Provenance Record"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-04T22:58:17.054011Z
updated_at: 2026-06-22T02:05:42.732625Z
---

# EXP-720 — Canonical Run Provenance Record

## Statement

The ecosystem shall define a canonical run provenance record, serving as the authoritative archival run record distinct from live execution state, capturing task reference, scenario and module digests, processor identity, backend identity, manifest references or digests, configuration, parameters, stochastic controls, timestamps, and result or evidence pointers.

## Rationale

Canonical provenance is required so the authoritative archival run record can support comparison, review, and reproduction without inferring critical execution context from mutable operational state.

## Traceability

- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-run-v1.json` (Experiment run v1 published schema)
- IMPLEMENTS → CONFIG `contracts/schema-publication-manifest.json` (Schema publication manifest entry for experiment-run-v1)
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-065-experiment-run-provenance-contract-boundary.md` (ADR-065 Experiment run provenance contract boundary)

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/accounting.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_reconciliation.go`
- TESTS → TEST `implementations/go/contract/admission/accounting_boundaries_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_owner_test.go`
