---
id: SEM-217
title: "Semantics Of External Knowledge Bindings"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T07:17:04.690343Z
updated_at: 2026-06-23T06:18:46.988350Z
---

# SEM-217 — Semantics Of External Knowledge Bindings

## Statement

The ecosystem shall define the semantic effect of external knowledge bindings, including when they annotate, constrain, refine, or align native meaning.

## Rationale

Requirement inventory expansion. External knowledge bindings need explicit semantics so they do not distort native meaning.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/concept/effects.go`
- TESTS → TEST `implementations/go/contract/concept/effects_test.go`
- TESTS → TEST `implementations/go/contract/concept/bindings_test.go`

- IMPLEMENTS → SPEC `specs/formal/participant-semantics/README.md` (SEM-217 external knowledge binding effect semantics)
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/shared-concept-model.md` (SEM-217 shared concept model binding-effect guidance)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-semantic-integrity.md` (Shared semantic integrity SEM-217 coverage row)
