---
id: RUN-300
title: "Processing Model And Lifecycle"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:07.574340Z
updated_at: 2026-04-11T03:02:10.624502Z
---

# RUN-300 — Processing Model And Lifecycle

## Statement

The ecosystem shall provide a processing model that carries valid scenarios through instantiation, compilation, planning, execution, and live observation while preserving scenario meaning across those stages.

## Rationale

Current state: partially implemented. The SDL ecosystem needs a processing model that preserves scenario meaning through live execution rather than leaving lifecycle behavior implicit or backend-defined, while keeping contracts and archival run artifacts as distinct concerns.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `28` (RUN-300: Processing Model And Lifecycle)
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- TESTS → TEST `implementations/go/processor/planning/objective_agreement_test.go`
