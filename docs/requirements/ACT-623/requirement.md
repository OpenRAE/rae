---
id: ACT-623
title: "Participant Episode Structure"
status: DRAFT
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:39:33.224963Z
updated_at: 2026-04-05T01:39:33.224963Z
---

# `ACT-623` participant episode structure

## Statement

The ecosystem shall support participant episode structure, including initialization, turn or interaction ordering, resettable starts, and end conditions, as a first-class participant concern.

## Rationale

Primary-source refresh shows that participant behavior is often organized as bounded episodes or turns rather than as an unstructured stream of actions.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Participant episode + budget model formal design (issue #122))
- IMPLEMENTS → GITHUB_ISSUE `309` (ACT-623 — Participant Episode Structure)
- IMPLEMENTS → SPEC `specs/sdl/sections.md` (ACT-623 first-class episode structure, runtime binding, and conformance contract)
- IMPLEMENTS → SPEC `specs/formal/participant-behavior-model/README.md` (ACT-623 first-class aggregate member for every behavior mode)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_episode_policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_deliveries.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/text.go`
- IMPLEMENTS → CODE_FILE `tools/policy/adr_policy.yaml` (ACT-623 public runtime binding interface for conformance)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_replay.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_protocol.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/fixtures.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/observability.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/semantics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/participant-episode-runtime-binding.md` (ACT-623 attachment, runtime binding, and conformance guide)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-309-participant-episode-runtime-binding.md` (ACT-623 runtime binding design)
- TESTS → TEST `implementations/go/internal/sdl/authoring/episode_closure_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/go/contract/admission/temporal_source_test.go`
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
