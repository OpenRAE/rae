---
id: RUN-308
title: "Concurrent Participant Execution"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:15:47.508932Z
updated_at: 2026-06-20T18:23:28.229464Z
---

# RUN-308 — Concurrent Participant Execution

## Statement

The runtime shall support concurrent participant execution and interaction over shared scenario state.

## Rationale

Requirement inventory expansion. Multi-participant experiments require runtime support for concurrent behavior over shared state.

## Traceability

- DOCUMENTS → GITHUB_ISSUE `74` (Participant runtime: state/history, lifecycle, shared state, concurrency (RUN-305-308))
- DOCUMENTS → PULL_REQUEST `414` (PR #414: docs: add participant runtime design)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-054-participant-runtime-observable-lifecycle.md` (ADR-054: Participant Runtime Observable Lifecycle)
- DOCUMENTS → SPEC `specs/formal/participant-runtime/README.md` (Participant Runtime Formal Design)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-joint-action-record-v1.json` (Participant joint-action record schema v1)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-time-management-context-v1.json` (Participant time-management context schema v1)
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- DOCUMENTS → GITHUB_ISSUE `1101` (Transactional rollback for concurrent participant reservations)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1101-concurrent-participant-rollback-preflight.md` (Concurrent batch rollback architecture and nonclaims)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_activity_policy.go`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Authored participant-interaction commutativity and merge-rule declarations)
