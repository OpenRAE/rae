---
id: GOV-901
title: "Versioning And Compatibility Rules"
status: ACTIVE
type: NON_FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-03T07:16:00.634358Z
updated_at: 2026-08-12T00:00:00.000000Z
---

# GOV-901 — Versioning And Compatibility Rules

## Statement

The ecosystem shall define versioning and compatibility rules for language, semantic, processing, contract, module, and experiment surfaces.

## Rationale

Requirement inventory expansion. Compatibility claims need explicit versioning and compatibility rules across language, semantics, processing, contracts, modules, and experiments.

## Traceability

- IMPLEMENTS → ADR `docs/decisions/adrs/adr-061-published-schema-evolution-policy.md` (ADR-061 Published Schema Evolution Policy)
- IMPLEMENTS → SPEC `contracts/schema-publication-manifest.json` (Schema Publication Manifest)
- IMPLEMENTS → POLICY `implementations/tooling/go/governance/publication_catalog.go`
- IMPLEMENTS → POLICY `implementations/tooling/go/governance/schema_publication.go`
- TESTS → TEST `implementations/tooling/go/internal/verification/remaining_test.go`
- IMPLEMENTS → GITHUB_ISSUE `90` (Issue #90: Versioning, deprecation & migration governance)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-075-ecosystem-versioning-deprecation-and-migration-governance.md` (ADR-075 Ecosystem Versioning, Deprecation, and Migration Governance)
- IMPLEMENTS → SPEC `specs/evolution/versioning-deprecation-and-migration.md` (Versioning, Deprecation, and Migration Specification)
- IMPLEMENTS → SPEC `specs/authority/authority-boundary.yaml` (Authority manifest: changelog.d/ removed from non-normative roots (GOV-901))
- IMPLEMENTS → POLICY `implementations/tooling/go/governance/authority_boundary.go`
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-019-normative-authority-boundary-manifest.md` (ADR-019 amended: changelog.d/ removed after release-please replaced towncrier (GOV-901))
- IMPLEMENTS → GITHUB_ISSUE `1111` (Exact-version CLI startup import boundary)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1111-gov-901-cli-version-startup-preflight.md` (Measured startup boundary and compatibility invariants)
- IMPLEMENTS → GITHUB_ISSUE `1097` (Standard CPython 3.14 support and bounded 3.15 admission)
- IMPLEMENTS → GITHUB_ISSUE `1100` (Fail-closed Nox option-value validation)
- IMPLEMENTS → GITHUB_ISSUE `1117` (Python 3.14-safe MCP test event-loop boundaries)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1097-python-314-support-preflight.md` (Blocking interpreter matrix, clean distribution smoke, and free-threaded preview boundary)
- IMPLEMENTS → CONFIG `.github/workflows/ci.yml` (Blocking CPython 3.11 through 3.14 matrix)
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
