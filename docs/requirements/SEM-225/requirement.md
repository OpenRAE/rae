---
id: SEM-225
title: "Realization Augmentation And Environment-Visibility Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:59:50.501378Z
updated_at: 2026-10-21T00:00:00Z
---

<a id="sem-225--realization-augmentation-and-environment-visibility-semantics"></a>

# SEM-225 realization augmentation and environment-visibility semantics

## Statement

The ecosystem shall define explicit semantics for processor or backend augmentation used to meet evidence, evaluation, or operational requirements.
These semantics shall cover augmentation that is environment-visible, participant-visible, or comparability-relevant.

## Rationale

Processors or backends can add instrumentation or other augmentation.
The ecosystem needs normative rules for these additions.
The rules state when an addition stays apparatus-only and when it forms part of the realized world.

## Traceability

- TESTS → TEST `implementations/go/contract/admission/materialization_refusal_test.go`

- IMPLEMENTS → GITHUB_ISSUE `1649` (Reports runtime descendants and refreshes their state.)
- IMPLEMENTS → SPEC `contracts/schemas/profiles/backend-profile-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/snapshots/runtime-snapshot-v1.json`

- IMPLEMENTS → GITHUB_ISSUE `1242` (Binds author scope that is open by default. Refuses unsupported work before materialization.)
- IMPLEMENTS → SPEC `specs/sdl/augmentation-scope.md` (Explains author burden. Defines scoped permission, pure preparation, and the refusal contract.)
- IMPLEMENTS → SPEC `contracts/provenance/sdl-lineage-ledger-v2.json` (Registers native lineage for the author scope field.)
- IMPLEMENTS → SPEC `contracts/schemas/plans/backend-augmentation-scope-v1.json` (Defines prospective SDL within bounds and references to requirements and impacts.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/augmentation_preparation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/import_policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/safe_state.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_evidence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/concerns.go`
- TESTS → TEST `implementations/go/contract/admission/augmentation_preparation_test.go`
- TESTS → TEST `implementations/go/processor/planning/materialization_test.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_composition_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_catalog_parity_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_lineage_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/tooling_cases_test.go`
- TESTS → TEST `implementations/tooling/go/bootstrap/bootstrap_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v24.json` (Replays against the bound source. Keeps prior captures and claim limits intact.)
- IMPLEMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1242-v24.json` (Runs the retained corpus against the integrated scope code.)

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_images.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_database.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_datastore.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/sdlrules/runtime_inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_dns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_forwarding.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_commands.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_runtime.go`
- TESTS → TEST `implementations/go/processor/realization/projection_test.go`
- TESTS → TEST `implementations/go/processor/planning/regeneration_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/artifact-requirements/artifact-requirement-v1.json` (Shares the native omission invariants across all SDL carriers.)
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (Shares the native omission invariants across all SDL carriers.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (Shares the native omission invariants across all SDL carriers.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Shares the native omission invariants across all SDL carriers.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Shares the native omission invariants across all SDL carriers.)

- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-066-observability-evidence-plane-separation.md` (ADR-066 Observability evidence plane separation)
- IMPLEMENTS → SPEC `specs/formal/observability-evidence-plane.md` (Formal observability/evidence plane specification)
- IMPLEMENTS → DOCUMENTATION `specs/sdl/observability-and-evidence.md` (SDL observability and evidence authoring catalog)
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-run-v1.json` (experiment-run-v1 SEM-225 augmentation disclosure schema)
- TESTS → TEST `implementations/go/contract/admission/run_joins_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1241` (Carries an attestation in valid SDL after materialization.)
- IMPLEMENTS → SPEC `specs/sdl/materialization-attestation.md` (Defines the full contract for disclosure in the world, provenance, and archives.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json` (Defines portable descriptive SDL shape and semantic invariants.)
- IMPLEMENTS → SPEC `contracts/schemas/plans/backend-materialization-attestation-v1.json` (Defines the contract for negotiated backend submission.)
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/materialization-archive-record-v1.json` (Keeps a distinct archive reference bound to bytes.)
- TESTS → TEST `implementations/go/contract/admission/materialization_reference_test.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_collection_projection_test.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_models_test.go`
- TESTS → TEST `implementations/go/contract/admission/associated_public_test.go`
- TESTS → TEST `implementations/go/contract/admission/associated_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_archive.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_execution.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/materialization.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_execution_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/source/keys.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/transformation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/synthesis.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/snapshot.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/associated.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/observability.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/validation/sdl_construction.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/projection_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
