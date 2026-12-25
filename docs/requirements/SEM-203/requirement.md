---
id: SEM-203
title: "Workflow Control Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:40.192269Z
updated_at: 2026-04-05T02:40:10.318695Z
---

# `SEM-203` workflow control semantics

## Statement

The ecosystem shall define explicit, portable control semantics for workflow branching, joining, calling, retry, completion, and execution history.

## Rationale

Current state: implemented. Explicit state-machine rules keep workflow meaning the same in each execution environment.

## Traceability

- TESTS → TEST `implementations/go/backend/stub/components_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/workflow_contract.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/workflow_contract_test.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL Sections Reference)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL Semantic Validation)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/testing.md` (SDL Testing Guide)
- CONSTRAINS → ADR `ADR-006` (Workflow Control Language Redesign)
- CONSTRAINS → ADR `ADR-007` (Lightweight Formal Methods Policy for Semantic Systems)
- CONSTRAINS → SPEC `specs/formal/workflows/state-machine.md` (Workflow State Machine)
- CONSTRAINS → SPEC `specs/formal/workflows/README.md` (Workflow Semantics Overview)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
