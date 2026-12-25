---
id: ASR-532
title: "Runtime Backend Result Integrity"
status: ACTIVE
type: NON_FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-05-18T04:25:47.598518Z
updated_at: 2026-11-06T00:00:00Z
---

# `ASR-532` runtime backend result integrity

## Statement

The runtime shall validate backend results at the execution boundary.
It shall reject or sanitize results that violate RAE-owned portable contracts, plan authority,
runtime-domain ownership, or snapshot-transition invariants. Rejections shall
preserve the trusted predecessor state and identify the violated invariant with
structured diagnostics.

## Rationale

ADR-004 and ADR-036 assign backend invocation and result validation to the RAE
runtime. Issue #158 characterizes that boundary with controlled result
perturbations. Certification of external backend implementations and verification of backend manifest truthfulness remain outside this requirement.
Infrastructure observation and malicious-backend containment also remain outside it.
Backend acceptance tests for every supported capability also remain outside this requirement.

## Traceability

- TESTS → TEST `implementations/go/backend/stub/components_test.go`

- IMPLEMENTS → GITHUB_ISSUE `1958` (Finite recursive verification work for unchanged large secret plans)
- DOCUMENTS → SPEC `specs/sdl/recursive-realization-constraints.md` (Shared finite authority profile and compiler evaluation admission)

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_execution.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_models_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_evaluation.go`
- TESTS → TEST `implementations/go/processor/realization/relations_reference_test.go`
- TESTS → TEST `implementations/go/processor/realization/portable_reference_test.go`


- TESTS → TEST `implementations/go/contract/admission/materialization_refusal_test.go`

- IMPLEMENTS → GITHUB_ISSUE `1649` (Runtime descendant reports and refresh)



- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/contract/admission/information_context_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_anchor_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/processor/planning/service_policy_edges_test.go`
- TESTS → TEST `implementations/go/conformance/realization/vectors_test.go`
- TESTS → TEST `implementations/go/backend/stub/state_boundaries_test.go`
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1204` (Granular realization and backend-result admission)
- IMPLEMENTS → SPEC `specs/formal/runtime-contracts/backend-result-admission.md`
- IMPLEMENTS → SPEC `specs/sdl/backend-realization-preparation.md`
- IMPLEMENTS → SPEC `specs/sdl/plan-realization-profiles.md`
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-105-recursive-partial-description-semantics.md`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1204-clause-mapping.md`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1204-runtime-result-integrity-preflight.md`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/import_constraints.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/source_provenance.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/headers.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/realization_offer_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_capability_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/manifest.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_manifest_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/graph_results.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/evaluation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/workflow_dispatch.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/domain.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/validation/sdl_construction.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/projection_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/node_collection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_profiles.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_admission.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_normalization.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_normalization_metadata.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_recursive.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_additional.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/concerns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_choices.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/concern.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/prepared_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/prepared_resource_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/execution_policy.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/prepared_node.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/prepared_selection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_requirements.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/profiles.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/envelope_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/evaluation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/resolve.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_mounts.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_support.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/evaluation_values.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/snapshot.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/support.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/support_process.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_runtime.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_restore.go`
- TESTS → TEST `implementations/go/processor/realization/os_evidence_binding_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_runtime_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_selection_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_credentials_test.go`
- TESTS → TEST `implementations/go/sdl/node_context_test.go`
- TESTS → TEST `implementations/go/processor/planning/identity_order_internal_test.go`
- TESTS → TEST `implementations/go/contract/admission/plan_profiles_test.go`
- TESTS → TEST `implementations/go/processor/planning/profiles_test.go`
- TESTS → TEST `implementations/go/processor/realization/coverage_processor_plan_test.go`
- TESTS → TEST `implementations/go/processor/realization/portable_boundary_test.go`
- TESTS → TEST `implementations/go/processor/planning/preparation_test.go`
- TESTS → TEST `implementations/go/processor/realization/mount_capability_edges_test.go`
- TESTS → TEST `implementations/go/processor/realization/projection_test.go`
- TESTS → TEST `implementations/go/contract/admission/temporal_assessment_test.go`
- TESTS → TEST `implementations/go/contract/admission/sdl_process_limits_test.go`
- TESTS → TEST `implementations/go/processor/realization/projection_reference_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
