---
id: ACT-622
title: "Participant Action-Space Modes"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:24:07.350185Z
updated_at: 2026-07-26T01:19:38.464457Z
---

# ACT-622 — Participant Action-Space Modes

## Statement

The ecosystem shall support participant action-space modes including open-ended action generation, constrained action forms, and enumerated candidate-action sets where appropriate.

## Rationale

Primary-source refresh shows that participant interaction surfaces vary between free-form and enumerated decision modes, and the ecosystem needs to support both without backend-specific reinterpretation.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/decision.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/flow_action_selection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/participant_wire.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/participant_action.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_snapshot.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_surface.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_action_domains.go`
- TESTS → TEST `implementations/go/processor/participant_relation_bounds_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_exposure_test.go`
- TESTS → TEST `implementations/go/contract/admission/control_context_test.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/README.md` (ACT-622 formal participant action-space semantics)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (ACT-622 instantiated scenario schema)
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (ACT-622 satisfiability evidence schema)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (ACT-622 instantiated snapshot schema)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (ACT-622 SDL authoring schema)
- IMPLEMENTS → GITHUB_ISSUE `303` (Issue #303: Participant Action-Space Modes)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-303-act-622-participant-action-space-modes-preflight.md` (ACT-622 architecture preflight)
