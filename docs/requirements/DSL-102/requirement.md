---
id: DSL-102
title: "Unambiguous Qualified References"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:39.601484Z
updated_at: 2026-04-05T01:18:33.771466Z
---

# DSL-102 — Unambiguous Qualified References

## Statement

The language shall support unambiguous qualified references across sections, workflows, and imported namespaces.

## Rationale

Current state: implemented. Cross-cutting references are central to scenario meaning and need one consistent surface instead of section-specific special cases.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/index.md` (SDL overview documenting bare and section-qualified cross-section references)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL sections reference for relationship endpoints, objective targets, named services, ACLs, and workflow step refs)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (Semantic validation rules for ambiguous refs, qualified alternatives, and workflow/window resolution)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (Runtime architecture for fail-closed bound references and canonical resolved runtime addresses)
- CONSTRAINS → ADR `docs/decisions/adrs/adr-003-workflows-targetable-subobjects-and-enum-variables.md` (ADR-003: targetable sub-objects and workflow step reference syntax)
- CONSTRAINS → ADR `docs/decisions/adrs/adr-004-sdl-runtime-layer.md` (ADR-004: canonical runtime addresses and fail-closed bound reference resolution)
- CONSTRAINS → SPEC `specs/formal/objectives/window-consistency.md` (Formal window-reference normalization and composition-ready invariants)
- CONSTRAINS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (SDL authoring schema exposing imports, objectives, workflows, and named cross-section surfaces)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
