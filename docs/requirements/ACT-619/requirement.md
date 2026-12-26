---
id: ACT-619
title: "Participant Tool And Affordance Profiles"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:24:06.900333Z
updated_at: 2026-10-26T03:30:54.561688+00:00
---

# ACT-619 — Participant Tool And Affordance Profiles

## Statement

The ecosystem shall support explicit participant tool and affordance profiles, including role-specific availability, visibility, and invocation constraints.

## Rationale

Primary-source refresh shows that participant behavior cannot be expressed or compared honestly unless the available tool and affordance surface is explicit.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `301` (Reusable participant tool profiles)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/decision.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_surface.go`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Published authoring schema for binding selectors)
- DOCUMENTS → SPEC `specs/formal/participant-behavior-model/README.md` (ACT-619 tool-profile rules TP-1 to TP-9 and conflict classes K1 to K5)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-301-participant-tool-profiles.md` (Profile design, alternatives, reconciliation and unsupported cases)
- DOCUMENTS → DOCUMENTATION `docs/migration/participant-tool-profiles.md` (Folding per-role specifications into one profile)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Tool-profile authoring reference)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_views.go`
- TESTS → TEST `implementations/go/processor/participant_deliveries_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`
- TESTS → TEST `implementations/go/cmd/researchobserve/formal_participants_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- TESTS → TEST `implementations/go/contract/admission/control_context_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_visibility.go`
