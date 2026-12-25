---
id: DSL-114
title: "External Knowledge Reference Surface"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T07:16:31.644847Z
updated_at: 2026-07-30T18:38:36.635787Z
---

# DSL-114 — External Knowledge Reference Surface

## Statement

The language shall provide author-facing constructs for declaring references and mappings between native constructs and external knowledge vocabularies, taxonomies, and enumerations.

## Rationale

Requirement inventory expansion. The author-facing language needs an explicit surface for external knowledge bindings when they matter.

## Traceability

- CONSTRAINS → ADR `docs/decisions/adrs/adr-001-scenario-description-language.md` (Issue-989 amendment authorizing externalized classification coverage)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/migration_classification.go`
- IMPLEMENTS → SPEC `specs/concept-authority/classification-migration.md` (Classification inventory, canonical disposition and migration contract)
- TESTS → TEST `implementations/go/contract/concept/bindings_test.go`
- IMPLEMENTS → GITHUB_ISSUE `989` (Replace domain-shaped SDL classifications with generic concept bindings)

- DOCUMENTS → DOCUMENTATION `specs/concept-authority/external-concept-bindings.md` (External concept binding normative specification)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#986` (Define portable external concept-scheme references and binding assertions)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/external.go`
- IMPLEMENTS → SPEC `contracts/schemas/concept-authority/external-concept-bindings-v1.json` (Published external concept bindings schema)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#104` (External knowledge reference surface (DSL-114))
- IMPLEMENTS → SPEC `contracts/schemas/candidate-synthesis/sdl-candidate-synthesis-input-v1.json` (sdl-candidate-synthesis-input-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/candidate-synthesis/sdl-candidate-synthesis-profile-v1.json` (sdl-candidate-synthesis-profile-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/candidate-synthesis/sdl-candidate-synthesis-record-v1.json` (sdl-candidate-synthesis-record-v1 published schema)
