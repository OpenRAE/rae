---
id: DSL-139
title: "Runtime Service-Family Structural Uniformity"
status: ACTIVE
type: CONSTRAINT
priority: MUST
wave: 1
created_at: 2026-05-30T06:21:25.596962Z
updated_at: 2026-05-30T06:21:58.525583Z
---

# DSL-139 — Runtime Service-Family Structural Uniformity

## Statement

The runtime service-family inventory surface shall be describable by one enforced set of structural invariants — singular-noun identifier fields validated as concrete symbols, Runtime-prefixed model classes, plural typed-child containers, an open-taxonomy/closed-vocabulary enum-sentinel rule, in-class validator wiring through a single dispatch with no free-function validators, a single runtime enum-parse helper, a single shared secret-redaction helper, registry registration with child references, and a required-profile guard on every discriminated spine — verified by an executable cross-family invariant lint, with all existing families reconciled to the same invariants.

## Rationale

Consistency epic #439 documents that the runtime service families forked conventions because each landed in its own PR with no shared chokepoint; #440/#441 are done, #442 (validation wiring, dual enum-parse helpers), #443 (3 id-naming styles, SshServerConfig class-name violation, process/processes twin, unenforced enum sentinels), and #444 (uneven doc/ADR coverage) remain. To survive expert review the SDL must be describable by one small invariant set, made executable rather than aspirational.

## Traceability

- TESTS → TEST `implementations/go/internal/contract/sdlrules/runtime_inventory_test.go`
- IMPLEMENTS → GITHUB_ISSUE `471` (Issue #471 runtime secret-name classifier boundary)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-057-runtime-secret-name-classifier-boundaries.md` (ADR-057 Runtime Secret-Name Classifier Boundaries)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (Runtime required-profile guard validation convention)
