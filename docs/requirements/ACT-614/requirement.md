---
id: ACT-614
title: "Temporal Behavior Profiles"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:15:08.208790Z
updated_at: 2026-09-21T00:00:00Z
---

# ACT-614 — Temporal Behavior Profiles

## Statement

The ecosystem shall support participant behavior profiles with schedules, cadence, dwell, timing constraints, and other temporal characteristics.

## Rationale

Requirement inventory expansion. Participant behavior over time is a first-class scenario concern rather than a backend-local pacing detail.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `216`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_execution.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_temporal_state.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_participant_temporal.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/sdlrules/temporal.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_temporal.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_support_autonomous.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/temporal_history.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/participant_action.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/temporal_assessment.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/declarations_build.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/safe_state.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_autonomous.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_runtime_sensors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/model_validators.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/autonomous.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/participant_wire.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_activity_policy.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/participant_model.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/autonomous-execution.md` (Schedules, cadence, dwell, deadlines and lifecycle)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Published authoring contract)
- IMPLEMENTS → SPEC `contracts/schemas/snapshots/runtime-snapshot-v1.json` (Published evidence and assessment carriers)
- DOCUMENTS → DOCUMENTATION `examples/scenarios/temporal-profiles/README.md` (User/automation mapping, capabilities and limits)
- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`
- TESTS → TEST `implementations/go/contract/admission/temporal_source_test.go`
- TESTS → TEST `implementations/go/contract/admission/temporal_assessment_test.go`
- TESTS → TEST `implementations/go/contract/admission/temporal_history_test.go`
- TESTS → TEST `implementations/go/contract/runtime/owned_boundaries_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-execution-binding-v1.json` (participant-execution-binding-v1 published schema)
