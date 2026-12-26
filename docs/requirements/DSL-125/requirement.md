---
id: DSL-125
title: "Participant Decision Exposure And Visibility Surface"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T02:10:21.414865Z
updated_at: 2026-10-31T00:00:00Z
---

# DSL-125 — Participant Decision Exposure And Visibility Surface

## Statement

The language shall support declaration of participant-visible decision surfaces and exposure policies, including what observations, control-context artifacts, hidden assets, benchmark-only assets, and other context are exposed, withheld, or role-scoped for participant decision-making.

## Rationale

Current state: identified gap. The imported research consistently treats the participant-visible decision surface as a first-class authored concern distinct from abstract behavior semantics and from hidden evaluation assets.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `300` (Authored exposure to participant decision surfaces)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_surface.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_authored_exposure.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/control_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/decision.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- IMPLEMENTS → SPEC `specs/sdl/participant-control-context.md` (Authored decision exposure and live authority boundaries)
- TESTS → TEST `implementations/go/contract/admission/control_context_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- TESTS → TEST `implementations/go/contract/admission/configuration_control_boundaries_test.go`
- TESTS → TEST `implementations/go/processor/participant_authored_exposure_test.go`
- TESTS → TEST `implementations/go/sdl/control_context_test.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/issue-300-clause-mapping.md` (Acceptance mapping)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/participant-decision-surface-v2-migration.md` (Compatibility and migration)
