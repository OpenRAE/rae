---
id: SEM-214
title: "Portable Semantics For Derived Context Views"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T06:15:26.934801Z
updated_at: 2026-06-23T00:11:28.940437Z
---

# SEM-214 — Portable Semantics For Derived Context Views

## Statement

The ecosystem shall define explicit meaning and comparability semantics for derived operational context views so their interpretation remains portable across runtimes and backends.

## Rationale

Requirement inventory expansion. Derived context views need normative meaning if they are to support portable participant behavior.

## Traceability

- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-context-view-v1.json` (Published participant context-view JSON Schema)
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/README.md` (SEM-214 participant semantics formal reference)
- IMPLEMENTS → SPEC `specs/formal/runtime-contracts/participant-backend-contracts.md` (Participant backend context-view contract semantics)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-060-participant-backend-facing-contract-surface.md` (ADR-060 participant backend-facing contract surface)
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/shared-semantic-integrity.md` (Shared semantic integrity reference for SEM-214)
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
