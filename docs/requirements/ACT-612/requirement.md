---
id: ACT-612
title: "Multi-Participant Coordination And Delegation"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:14:53.343616Z
updated_at: 2026-09-16T00:00:00Z
---

# ACT-612 — Multi-Participant Coordination And Delegation

## Statement

The ecosystem shall support explicit coordination, delegation, cooperation, competition, and supervision relationships among participants.

## Rationale

Requirement inventory expansion. Real exercises and agentic experiments require participant relationships beyond isolated single-actor behavior.

## Traceability

- TESTS → TEST `implementations/go/processor/participant_relation_bounds_test.go`

- IMPLEMENTS → GITHUB_ISSUE `214`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_participant_relations.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/editor_purposes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → SPEC `specs/sdl/participant-relationships.md`
- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json`
- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- IMPLEMENTS → SPEC `specs/sdl/references.md` (Participant reference domains, phases, and rejection rules)
- TESTS → TEST `implementations/tooling/go/governance/sdl_catalog_parity_reference_test.go`
