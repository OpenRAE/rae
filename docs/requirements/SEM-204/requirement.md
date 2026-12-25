---
id: SEM-204
title: "Workflow Compensation Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:40.306252Z
updated_at: 2026-04-05T02:41:37.997067Z
---

# `SEM-204` workflow compensation semantics

## Statement

The ecosystem shall define explicit compensation semantics for registration, triggering, ordering, and observation of compensating actions.

## Rationale

Current state: implemented.
Each workflow declares its compensation behavior.
Its meaning stays the same in each backend.
A backend must not invent local rollback rules.

## Traceability

- TESTS → TEST `implementations/go/backend/stub/components_test.go`

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL Sections Reference)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/testing.md` (SDL Testing Guide)
- CONSTRAINS → ADR `ADR-006` (Workflow Control Language Redesign)
- CONSTRAINS → SPEC `specs/formal/workflows/compensation.md` (Workflow Compensation Semantics)
- CONSTRAINS → SPEC `specs/formal/workflows/README.md` (Workflow Semantics Overview)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/workflow-results.md` (Workflow Result Contracts)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/workflows.go`
- TESTS → TEST `implementations/go/processor/workflows_test.go`
