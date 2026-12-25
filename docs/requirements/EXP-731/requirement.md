---
id: EXP-731
title: "Evidence Requirement Refinement And Extension"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:59:50.735706Z
updated_at: 2026-06-28T18:07:50.939641Z
---

# EXP-731 — Evidence Requirement Refinement And Extension

## Statement

The ecosystem shall support task-, run-, or study-level refinement and extension of authored data and evidence requirements without silently rewriting authored scenario meaning.

## Rationale

Different experiments may need to add or tighten evidence requirements without changing the base scenario contract, and that relationship needs to be explicit rather than implicit.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `128` (Issue #128 - Observability evidence conformance implementation)
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- IMPLEMENTS → GITHUB_ISSUE `341` (Issue #341 - Evidence Requirement Refinement And Extension)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/evidence_relation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/factorial.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/planning.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/document.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/study_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/evidence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/capture_inputs.go`
- IMPLEMENTS → CONFIG `contracts/profiles/semantic-comparison/reference-v2.json` (Current task, run, and study relation-aware comparison projections)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/comparison.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_provenance.go`
- IMPLEMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment-core evidence refinement and extension semantics)
- TESTS → TEST `implementations/go/contract/admission/evidence_relation_test.go`
- TESTS → TEST `implementations/go/contract/admission/coverage_experiment_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`

- TESTS → TEST `implementations/go/contract/admission/accounting_boundaries_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_owner_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_study.go`
