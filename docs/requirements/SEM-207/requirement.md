---
id: SEM-207
title: "Declarative Objective Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:55:58.710666Z
updated_at: 2026-05-10T19:42:47.837158Z
---

# SEM-207 — Declarative Objective Semantics

## Statement

The ecosystem shall define explicit semantics for objective actor binding, target resolution, success interpretation, windows, and dependency ordering.

## Rationale

Requirement inventory phase. Status audit deferred until the full canonical graph is complete.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_objectives.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_objective_window.go`
- IMPLEMENTS → SPEC `specs/sdl/participant-identity.md` (Ownership, assignment, and action constraints)
- TESTS → TEST `implementations/go/processor/participant_relation_bounds_test.go`

- IMPLEMENTS → DOCUMENTATION `specs/formal/objectives/declarative-objective-semantics.md` (SEM-207 formal semantic boundary (canonical inputs, required semantics, cross-cutting gates, anti-patterns, implementation mapping))
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/objective-semantics.md` (SEM-207 implementer-facing reference note (ADR-016 governed))
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/processor/planning/objective_agreement_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/proposition-truth-result-v1.json` (proposition-truth-result-v1 published schema)
