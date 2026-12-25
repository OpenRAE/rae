---
id: GOV-903
title: "Migration And Upgrade Paths"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-03T07:16:00.908374Z
updated_at: 2026-07-11T01:46:42.049621Z
---

# GOV-903 — Migration And Upgrade Paths

## Statement

The ecosystem shall support migration and upgrade paths across language, processing, module, task, run, and study versions.

## Rationale

Requirement inventory expansion. Evolution requires explicit migration and upgrade paths across language, processing, module, task, run, and study artifacts.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/sdl/versioned_source.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/transformation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/specificity.go`
- TESTS → TEST `implementations/go/sdl/versioned_source_test.go`
- TESTS → TEST `implementations/go/sdl/transformation_test.go`
- TESTS → TEST `implementations/go/sdl/specificity_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/migration_classification.go`
- TESTS → TEST `implementations/go/contract/concept/bindings_test.go`

- IMPLEMENTS → ADR `docs/decisions/adrs/adr-075-ecosystem-versioning-deprecation-and-migration-governance.md` (ADR-075 Ecosystem Versioning, Deprecation, and Migration Governance)
- IMPLEMENTS → SPEC `specs/evolution/versioning-deprecation-and-migration.md` (Versioning, Deprecation, and Migration Specification)
- IMPLEMENTS → GITHUB_ISSUE `90` (Issue #90: Versioning, deprecation & migration governance)

- IMPLEMENTS → GITHUB_ISSUE `1210` (Progressive semantic revision and migration boundary)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/migration.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_analysis.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_supplement.go`
- TESTS → TEST `implementations/go/contract/admission/source_provenance_test.go`
- TESTS → TEST `implementations/go/processor/analysis/synthesis_refusal_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/research/lineage/source-audit-2026-09-14.md` (Immutable source revisions and digest-bound capture for the current lineage ledger)
- IMPLEMENTS → SPEC `specs/evolution/progressive-semantics.md` (Revision compatibility and identity contract)
- IMPLEMENTS → DOCUMENTATION `docs/migration/progressive-semantics.md` (Breaking semantic cutover and migration procedure)
- TESTS → TEST `implementations/go/sdl/snapshot_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/migration_test.go`
- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/migration_classification_source.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/app/semantic/sdl.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/validation/sdl_construction.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/comparison.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/subjects.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/document.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_catalog_parity_reference_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/editor_complete.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_retest_boundary_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_lineage_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`


- IMPLEMENTS → CODE_FILE `implementations/go/sdl/snapshot.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/source_provenance.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/headers.go`

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/lineage_model.go`





- TESTS → TEST `implementations/go/contract/admission/trial_join_boundaries_test.go`

- TESTS → TEST `implementations/go/processor/analysis/solver_test.go`


- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`

- TESTS → TEST `implementations/go/internal/sdl/authoring/review_operations_test.go`



- IMPLEMENTS → ADR `docs/decisions/adrs/adr-080-revision-pinned-sdl-lineage-and-provenance-ledger.md` (Amended current lineage authority for issue #1210)

- IMPLEMENTS → ADR `docs/decisions/adrs/adr-095-participant-decision-epoch-state-cut-and-delivery-semantics.md` (Amended current lineage authority for issue #1210)

- TESTS → TEST `implementations/go/processor/realization/compute_authority_test.go`
- TESTS → TEST `implementations/go/processor/realization/evaluation_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/provenance/sdl-lineage-ledger-v1.json` (sdl-lineage-ledger-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-semantic-migration-context-v1.json` (sdl-semantic-migration-context-v1 published schema)
