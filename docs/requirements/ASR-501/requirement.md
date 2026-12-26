---
id: ASR-501
title: "Normative Machine-Readable Schemas"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:40:05.256734Z
updated_at: 2026-05-11T00:48:09.850578Z
---

# ASR-501 — Normative Machine-Readable Schemas

## Statement

The ecosystem shall publish authoritative normative machine-readable schemas for its external contracts, independent of any single reference implementation or code-generation pipeline.

## Rationale

Current state: partially implemented. Checked-in normative schemas exist under contracts/schemas, but publication and verification tooling still target legacy paths and the external contract inventory is not yet complete across the intended ecosystem surface.

## Traceability

- DOCUMENTS → DOCUMENTATION `contracts/README.md` (Contracts Overview)
- DOCUMENTS → DOCUMENTATION `contracts/schemas/README.md` (Schemas Overview)
- CONSTRAINS → ADR `ADR-009` (Normative Artifact Authority and Repository Structure)
- CONSTRAINS → SPEC `contracts/schemas/sdl/scenario-instantiation-request-v1.json` (Scenario Instantiation Request Schema)
- CONSTRAINS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v1.json` (Backend Manifest Schema)
- CONSTRAINS → SPEC `contracts/schemas/control-plane/workflow-result-envelope-v1.json` (Workflow Result Envelope Schema)
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- DOCUMENTS → GITHUB_ISSUE `#5` (Fix normative schema publication and verification paths)
- IMPLEMENTS → PULL_REQUEST `369` (PR #369 feat(sdl): add runtime inventory surfaces)
- IMPLEMENTS → CONFIG `contracts/schema-publication-manifest.json` (Schema Publication Manifest)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/publication_catalog.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/schema_publication.go`
- TESTS → TEST `implementations/tooling/go/internal/verification/remaining_test.go`
- IMPLEMENTS → PULL_REQUEST `134` (PR #134 Add schema publication manifest verification)
- IMPLEMENTS → GITHUB_ISSUE `65` (Issue #65 Normative machine-readable schemas)
- CONSTRAINS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (SDL authoring schema with runtime inventory, filesystem, mount, container, and health fields)
- CONSTRAINS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Instantiated SDL schema with normalized runtime inventory, filesystem, mount, container, and health fields)
- DOCUMENTS → GITHUB_ISSUE `363` (Issue #363 requires normative SDL schema coverage for runtime filesystem inventory fields)
- DOCUMENTS → GITHUB_ISSUE `368` (Issue #368 requires normative SDL schema coverage for container host/security/mount fields)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/json_routes.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/published-schema-coverage.md` (The published-schema coverage rule, repair order, and coverage association shape)
- IMPLEMENTS → CONFIG `contracts/schema-publication/entries/raes-semantic-invariants-v1.json` (Declared alternate coverage for the embedded-annotation profile)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/schema_coverage.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/coverage_declaration.go`
- TESTS → TEST `implementations/go/processor/analysis/synthesis_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1330` (Issue #1330 detect missing fixture or formal coverage for published schemas)
- IMPLEMENTS → SPEC `contracts/schemas/profiles/raes-semantic-invariants-v1.json` (raes-semantic-invariants-v1 published schema)
