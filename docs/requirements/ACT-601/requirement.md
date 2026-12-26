---
id: ACT-601
title: "Declarative Participant Framing"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 1
created_at: 2026-04-03T05:40:05.746489Z
updated_at: 2026-05-18T00:27:11.473469Z
---

# ACT-601 — Declarative Participant Framing

## Statement

The language shall support declarative participant framing covering identity, role, starting conditions, authority anchors, and operating scope.

## Rationale

Requirement inventory expansion. Participant framing must describe who acts, under what initial conditions, and within what declared scope.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → SPEC `specs/sdl/participant-identity.md` (Participant identity and role boundary)
- TESTS → TEST `implementations/go/processor/participant_relation_bounds_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- TESTS → TEST `implementations/tooling/go/governance/adr_test.go`

- IMPLEMENTS → ADR `docs/decisions/adrs/adr-020-declarative-participant-framing-boundaries.md` (ADR-020 Declarative Participant Framing Boundaries)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- IMPLEMENTS → GITHUB_ISSUE `70` (Declarative participant framing (ACT-601))
