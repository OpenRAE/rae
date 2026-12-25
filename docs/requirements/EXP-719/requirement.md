---
id: EXP-719
title: "Treatment And Controlled Variation Design"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-04-03T07:58:36.711782Z
updated_at: 2026-10-25T03:14:54.767864Z
---

# EXP-719 — Treatment And Controlled Variation Design

## Statement

The ecosystem shall support first-class treatment, factor, condition, and controlled-variation definitions for studies and repeated runs.

## Rationale

Requirement inventory expansion. Designed variation is a distinct experiment concern and should not be left implicit inside ad hoc run metadata.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `1666` (Compile and verify typed factorial treatments)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/compiler.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/treatment_effects.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/authoring_sources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/schedule.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_replacement_history.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/replacement.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/consumer.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/apparatus.go`
- TESTS → TEST `implementations/go/contract/admission/run_provenance_test.go`
- TESTS → TEST `implementations/go/sdl/snapshot_test.go`
- TESTS → TEST `implementations/go/contract/admission/trial_join_boundaries_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/typed-factorial-example.md` (Explain supported forms and public lifecycle use)

- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-binding-descriptors-v1.json` (experiment-binding-descriptors-v1 published schema)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/scalar.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/factorial.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/planning.go`
- TESTS → TEST `implementations/go/contract/admission/factorial_test.go`
- TESTS → TEST `implementations/go/contract/admission/allocation_test.go`
- TESTS → TEST `implementations/go/contract/admission/allocation_boundaries_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_plan.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_configuration.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/study_conditions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/allocation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_yaml.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/base/randstream/randstream.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/inputs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/types.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/policies.go`
- IMPLEMENTS → GITHUB_ISSUE `275`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/batch-execution-receipt-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-authoring-input-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-study-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/admitted-trial-plan-v1.json`
- TESTS → TEST `implementations/go/contract/admission/experiment_yaml_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_provenance.go`
- TESTS → TEST `implementations/go/processor/trial/configuration_test.go`
