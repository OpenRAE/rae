---
id: SEM-222
title: "Participant Episode, Reset, And Termination Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:39:33.467882Z
updated_at: 2026-08-02T17:17:19.167051Z
---

# SEM-222 — Participant Episode, Reset, And Termination Semantics

## Statement

The ecosystem shall define explicit semantics for participant episode boundaries, initialization, reset behavior, completion, timeout, truncation, interruption, and other termination outcomes.

## Rationale

Primary-source refresh shows that episode lifecycle meaning must be explicit if participant runs, trajectories, and benchmarks are to remain portable and comparable.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Participant episode + budget model formal design (issue #122))
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/closure.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → GITHUB_ISSUE `2118` (Reject closure aliases and define ties.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_episode_policies.go` (Check assertion meaning in Go.)
- IMPLEMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Define closure choices, time, and external interruption.)
- TESTS → TEST `implementations/go/internal/sdl/authoring/episode_closure_test.go` (Check Go closure meaning and bound refs.)
- IMPLEMENTS → SPEC `specs/sdl/sections.md` (Define closure meaning and policy choices.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go` (Keep module refs within their own namespace.)
