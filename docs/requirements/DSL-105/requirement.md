---
id: DSL-105
title: "Typed Parsing, Normalization, And Authoritative SDL Format"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:55:57.534488Z
updated_at: 2026-04-05T00:58:02.608558Z
---

# DSL-105 — Typed Parsing, Normalization, And Authoritative SDL Format

## Statement

The language shall define one authoritative SDL source format with typed parsing, structural normalization, shorthand expansion, and clean rejection of incompatible dialects.

## Rationale

Requirement inventory phase. Status audit deferred until the full canonical graph is complete.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/parser.md` (SDL parser behavior: normalization, shorthands, and SDL-only format boundary)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/testing.md` (SDL testing strategy covering parser normalization and format boundary)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/index.md` (SDL overview linking parser behavior and authoritative usage)
- CONSTRAINS → ADR `docs/decisions/adrs/adr-001-scenario-description-language.md` (ADR-001: SDL-only parsing and format boundary)
- CONSTRAINS → ADR `docs/decisions/adrs/adr-009-normative-artifact-authority-and-repository-structure.md` (ADR-009: authoritative artifact authority)
- CONSTRAINS → SPEC `contracts/schemas/README.md` (Authoritative machine-readable schema artifacts)
- CONSTRAINS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Versioned authoritative SDL authoring schema)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/internal/sdl/source/fuzz_test.go`
- IMPLEMENTS → GITHUB_ISSUE `429` (SDL cannot express scenario-native network-sensor (NSM/IDS) monitoring posture)
- IMPLEMENTS → PULL_REQUEST `435` (added: runtime network sensor posture)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (SDL authoring schema network_sensors contract)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Instantiated scenario schema network_sensors contract)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-042-network-sensor-runtime-monitoring.md` (ADR-042 Network Sensor Runtime Monitoring)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL validation documentation for runtime network sensors)
- IMPLEMENTS → GITHUB_ISSUE `720` (Reject duplicate YAML keys and normalized-key collisions before SDL construction)
- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- DOCUMENTS → SPEC `specs/sdl/document-model.md` (Normative SDL mapping identity and construction semantics)
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
- IMPLEMENTS → PULL_REQUEST `731` (Reject ambiguous SDL mapping keys)
- DOCUMENTS → SPEC `specs/sdl/diagnostics.md` (Normative SDL parse diagnostic contract)
