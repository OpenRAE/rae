---
id: ACT-605
title: "Declarative Baseline Behavior Profiles"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:02:32.681038Z
updated_at: 2026-08-01T18:41:07.253514Z
---

# ACT-605 — Declarative Baseline Behavior Profiles

## Statement

The ecosystem shall support declarative baseline and background behavior profiles for non-adversarial participants, including user activity patterns and other ambient scenario activity.

## Rationale

Requirement inventory expansion. Realistic scenarios require first-class specification of background participant behavior, not only adversarial and defensive activity.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-semantics/autonomous-execution.md` (Autonomous participant execution formal specification)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-213-act-605-baseline-behavior-profiles-preflight.md` (ACT-605 reconciliation preflight)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-092-autonomous-benign-participants-under-shared-time.md` (ADR-092 autonomous participant authority)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_execution.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/contract/admission/sdl_process_limits_test.go`
- IMPLEMENTS → GITHUB_ISSUE `213` (Issue #213)
- TESTS → TEST `implementations/go/contract/admission/temporal_assessment_test.go`
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_activity_policy.go`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-execution-control-v1.json` (participant-execution-control-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-execution-service-state-v1.json` (participant-execution-service-state-v1 published schema)
