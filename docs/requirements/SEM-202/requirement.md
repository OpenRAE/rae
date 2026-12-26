---
id: SEM-202
title: "Objective Window Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:40.080129Z
updated_at: 2026-04-05T02:39:01.699426Z
---

# SEM-202 — Objective Window Semantics

## Statement

The ecosystem shall define a shared semantic model for objective windows, referenced scopes, reachability, and refresh behavior.

## Rationale

Current state: implemented. Objective windows are a semantic surface whose meaning must remain consistent across validation, compilation, and planning.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL Semantic Validation)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL Sections Reference)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture)
- CONSTRAINS → ADR `ADR-007` (Lightweight Formal Methods Policy for Semantic Systems)
- CONSTRAINS → POLICY `docs/explain/reference/coding-standards.md` (Coding Standards for Semantic Systems)
- CONSTRAINS → SPEC `specs/formal/objectives/window-consistency.md` (Objective Window Consistency)
- CONSTRAINS → SPEC `specs/formal/objectives/README.md` (Objective Semantics Overview)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
- TESTS → TEST `implementations/go/processor/planning/objective_agreement_test.go`
