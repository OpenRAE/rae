---
id: AUT-810
title: "Safe Deterministic RAES Artifact Transformations"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T07:16:00.056251Z
updated_at: 2026-08-01T15:51:08.409328Z
---

# AUT-810 — Safe Deterministic RAES Artifact Transformations

## Statement

RAES shall provide pure, deterministic, provenance-preserving refactoring and transformation operations over canonical RAES SDL and portable contract artifacts, with semantic preservation or explicit loss diagnostics. Pack-aware file orchestration and user-interface workflows remain outside RAES.

## Rationale

Narrowed to the RAES semantic transformation kernel; env-packs and Hub own pack workflows and presentation.

## Traceability

- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#265` (Safe deterministic RAES artifact transformations (AUT-810))
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/transformation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/synthesis.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/transformation_bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/transformations.go`
- IMPLEMENTS → SPEC `contracts/schemas/artifact-transformations/artifact-transformation-report-v1.json` (AUT-810 published transformation report schema)
- IMPLEMENTS → PROOF `specs/formal/artifact-transformations/README.md` (AUT-810 semantic-preservation proof record)
- TESTS → TEST `implementations/go/conformance/transformations_test.go`
- TESTS → TEST `implementations/go/contract/concept/bindings_test.go`
- IMPLEMENTS → GITHUB_ISSUE `265` (Safe deterministic RAES artifact transformations (AUT-810))
