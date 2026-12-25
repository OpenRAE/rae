---
id: SEM-201
title: "Fail-Closed Semantic Validation"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:39.964723Z
updated_at: 2026-04-05T02:37:32.171675Z
---

# SEM-201 — Fail-Closed Semantic Validation

## Statement

The ecosystem shall reject semantically ambiguous, dangling, cyclic, or otherwise inconsistent scenario descriptions before runtime compilation.

## Rationale

Current state: implemented. Fail-closed validation prevents unresolved meaning from leaking into planners, runtimes, or backends.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL Semantic Validation)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/index.md` (SDL Overview)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL Sections Reference)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/testing.md` (SDL Testing Guide)
- CONSTRAINS → ADR `ADR-007` (Lightweight Formal Methods Policy for Semantic Systems)
- CONSTRAINS → POLICY `docs/explain/reference/coding-standards.md` (Coding Standards for Semantic Systems)
- CONSTRAINS → SPEC `specs/formal/README.md` (Formal Specs Overview)
- CONSTRAINS → SPEC `specs/formal/workflows/README.md` (Workflow Semantics Overview)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/internal/sdl/source/fuzz_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/processor/planning/objective_agreement_test.go`
- IMPLEMENTS → ADR `ADR-082` (Authored Identity Domain Topology)
- IMPLEMENTS → GITHUB_ISSUE `763` (SDL gap: authored domain topology (DC role / domain-join) for domain-backed realization)
