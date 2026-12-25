---
id: EXP-715
title: "Observation Capability Declaration"
status: ACTIVE
type: INTERFACE
priority: MUST
wave: 2
created_at: 2026-04-03T06:39:29.450399Z
updated_at: 2026-06-22T15:43:18.790479Z
---

# EXP-715 — Observation Capability Declaration

## Statement

The ecosystem shall require backends to declare supported observation and evidence-collection capabilities separately from execution capabilities.

## Rationale

Requirement inventory expansion. Observation support must be declared explicitly so the runtime remains agnostic and experiment claims remain honest.

## Traceability

- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1237` (Centralize capture admission and evidence proof authority)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/capture/capture.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_evidence_content.go`
- TESTS → TEST `implementations/go/internal/contract/capture/capture_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/coverage_experiment_evidence_test.go`
- DOCUMENTS → DOCUMENTATION `docs/migration/required-capture-admission.md` (Governed capture dimension extension seam)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1237-capture-proof-authority-preflight.md` (Capture and evidence authority guardrails)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md` (ADR-064 Experiment Evidence and Measure Contract Boundary)
- DOCUMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment Core Formal Specification)
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- IMPLEMENTS → GITHUB_ISSUE `236` (Observation Capability Declaration (EXP-715))
- IMPLEMENTS → GITHUB_ISSUE `88` (Experiment evidence & measures (EXP-707, EXP-708, EXP-709, EXP-715))
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_capability_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/evidence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/capture_inputs.go`
