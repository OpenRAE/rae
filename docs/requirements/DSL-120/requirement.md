---
id: DSL-120
title: "Participant Episode Structure And Termination Surface"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:39:32.895216Z
updated_at: 2026-04-05T01:39:32.895216Z
---

# `DSL-120` — Participant episode structure and termination surface

## Statement

The language shall support authored participant episode structure.
This structure includes initialization, turn or interaction structure, termination conditions, truncation conditions, and reset-related declarations where tasks or experiments require them.

## Rationale

Primary-source refresh shows that participant-supporting ecosystems frequently treat episodes, turns, reset behavior, and termination structure as first-class authored concerns rather than backend-local conventions.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Participant episode + budget model formal design (issue #122).)
- IMPLEMENTS → GITHUB_ISSUE `307` (DSL-120 — Participant Episode Structure And Termination Surface.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/episode_intent.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/combine.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/declarations.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_episode_policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_deliveries.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_replay.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_protocol.go`
- IMPLEMENTS → SPEC `specs/sdl/sections.md` (DSL-120 normative participant episode structure contract.)
- IMPLEMENTS → SPEC `specs/sdl/references.md` (DSL-120 episode policy reference semantics.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (DSL-120 governed authoring schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (DSL-120 governed instantiated scenario schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (DSL-120 governed instantiated scenario snapshot schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json` (DSL-120 governed materialized scenario schema.)
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (DSL-120 governed satisfiability evidence schema.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/participant-episode-policies.md` (DSL-120 episode policy authoring guide.)
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_explicitness_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- IMPLEMENTS → GITHUB_ISSUE `2118` (Reject closure aliases and define ties.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_episode_policies.go` (Check assertion meaning in Go.)
- IMPLEMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Define closure choices, time, and external interruption.)
- TESTS → TEST `implementations/go/internal/sdl/authoring/episode_closure_test.go` (Check Go closure meaning and bound refs.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go` (Keep module refs within their own namespace.)
