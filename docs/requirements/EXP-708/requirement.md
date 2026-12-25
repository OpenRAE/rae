---
id: EXP-708
title: "Captured Artifact And Observation Model"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-03T06:39:28.640175Z
updated_at: 2026-06-22T02:15:38.425669Z
---

<a id="exp-708--captured-artifact-and-observation-model"></a>

# EXP-708 captured artifact and observation model

## Statement

The ecosystem shall support first-class models for raw captured evidence.
These models shall cover observations, traces, telemetry, artifacts, and other run evidence.

## Rationale

This requirement expands the inventory.
Raw captured evidence needs an explicit model.
Backend-local logs and result blobs must not be its only form.

## Traceability

- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`

- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v20.json` (Records a replay of production cases against the integrated source for issue #1237 within stated bounds.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1237-v19.json` (Records a replay of coverage against the bound source. Keeps the existing claim limits.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/capture/capture.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_capability_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/evidence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/capture_inputs.go`
- TESTS → TEST `implementations/go/internal/contract/capture/capture_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1237` (Gives capture admission and evidence proof one source of authority.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_evidence_records.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_evidence_content.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/study_joins.go`
- TESTS → TEST `implementations/go/contract/admission/coverage_experiment_evidence_test.go`
- DOCUMENTS → DOCUMENTATION `docs/migration/required-capture-admission.md` (Explains how to use proof and extend evidence output.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1237-capture-proof-authority-preflight.md` (Sets the authority rules for capture and evidence.)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md` (ADR-064 Experiment Evidence and Measure Contract Boundary)
- DOCUMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment Core Formal Specification)
- IMPLEMENTS → GITHUB_ISSUE `88` (Experiment evidence & measures (EXP-707, EXP-708, EXP-709, EXP-715))
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/study_conditions.go`
