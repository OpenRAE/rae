---
id: DSL-435
title: "Stateful Realization Resource Declarations"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-07-15T02:40:07.724312Z
updated_at: 2026-10-21T00:00:00Z
---

# `DSL-435` — Stateful realization resource declarations

## Statement

The language and processor shall support first-class, backend-neutral declarations for generated artifacts and persistent volumes.
They shall compile these declarations into provisioning resources with stable addresses, validated dependency ordering, and exact realization provenance.
They shall require provisioner manifests to declare honest support before dispatch.

## Rationale

Downstream scenarios need to declare generated certificate/configuration artifacts and persistent data volumes as desired state.
Reusing observed runtime mounts, generic metadata, content placement, or provider-specific fragments loses lifecycle, access, sensitivity, provenance, dependency, and capability semantics.
It also permits unsupported realization to proceed ambiguously.

## Traceability

- TESTS → TEST `implementations/tooling/go/governance/sdl_catalog_parity_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_lineage_reference_test.go`
- DOCUMENTS → SPEC `specs/sdl/stateful-resources.md` (Stateful realization resources)
- TESTS → TEST `implementations/go/contract/admission/stateful_test.go`
- IMPLEMENTS → ADR `docs/decisions/issue-780-dsl-435-stateful-realization-resources-preflight.md` (DSL-435 stateful realization resources preflight decision)
- IMPLEMENTS → CONFIG `contracts/schema-publication-manifest.json` (Published SDL schema manifest)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (Instantiated scenario snapshot schema)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Instantiated scenario schema)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (SDL authoring input schema)
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/stateful.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_manifest_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_capability_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/manifest.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/prepared_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/prepared_resource_context.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1010` (SSH generated-artifact output isolation)
- IMPLEMENTS → ADR `docs/decisions/issue-1010-ssh-generated-artifact-output-isolation-preflight.md` (SSH generated-artifact output isolation preflight)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_workflow_records.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/stateful.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/service_materialization.go`
- IMPLEMENTS → ADR `docs/decisions/issue-1276-per-run-random-values-preflight.md` (Configurable per-run random values preflight)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1276` (Configurable random value generation for per-run scenario values)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/projection_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_provenance.go`
- TESTS → TEST `implementations/go/processor/prepared_resource_context_test.go`
- TESTS → TEST `implementations/go/processor/planning/regeneration_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/internal/contract/capture/capture_test.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_refusal_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
