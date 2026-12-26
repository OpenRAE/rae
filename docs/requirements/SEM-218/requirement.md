---
id: SEM-218
title: "Explicitness And Realization Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-05T00:54:58.405111Z
updated_at: 2026-10-31T00:00:00Z
---

# SEM-218 — Explicitness And Realization Semantics

## Statement

The ecosystem shall define semantics distinguishing binding author declarations from concerns left open to processor or backend realization, including when realization is permitted, when explicit declarations must be honored, and when unsupported exact requirements must be rejected rather than silently approximated.

## Rationale

Current state: identified gap. Honest portability requires normative semantics for what is binding, what may be realized later, and when approximation is forbidden.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_composition.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description_assertions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description_coverage.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description_promotion.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description_reporting.go`
- TESTS → TEST `implementations/go/contract/admission/description_operations_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_evaluation.go`
- TESTS → TEST `implementations/go/processor/realization/relations_reference_test.go`
- TESTS → TEST `implementations/go/processor/realization/portable_reference_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1805-open-concern-disclosure-design.md` (Explicit open readback and failed inventory architecture)

- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/prepared_node.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/artifact.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/artifact.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/artifacts.go`
- TESTS → TEST `implementations/go/contract/admission/materialization_refusal_test.go`
- TESTS → TEST `implementations/go/processor/planning/descendants_test.go`
- TESTS → TEST `implementations/go/processor/realization/artifact_boundary_test.go`
- TESTS → TEST `implementations/go/processor/realization/artifact_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1697-prepared-provenance-design.md` (Prepared provenance architecture, security and data flows)



- IMPLEMENTS → GITHUB_ISSUE `1649` (Runtime descendant reports and refresh)
- IMPLEMENTS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json`
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-run-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/materialization-archive-record-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/backend-runtime-descendants-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/evaluation-plan-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/orchestration-plan-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/provisioning-plan-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1649-runtime-descendants-design.md`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1649-runtime-descendants-preflight.md`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1649-runtime-descendants-verification.md`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/runtime-descendant-inventory.md`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_archive.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_execution.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/materialization.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_lineage.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/backend/stub/observations_test.go`
- TESTS → TEST `implementations/go/contract/admission/realization_observation_test.go`
- IMPLEMENTS → SPEC `specs/formal/runtime-contracts/backend-result-admission.md`



- IMPLEMENTS → GITHUB_ISSUE `1237` (Canonical source sufficiency at substrate admission boundaries)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/evaluation_substrate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_bounds.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_support.go`



- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/sdlrules/runtime_inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_database.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_datastore.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/concerns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_runtime_keys.go`
- TESTS → TEST `implementations/go/internal/contract/sdlrules/runtime_inventory_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/processor/realization/concerns_test.go`
- TESTS → TEST `implementations/go/processor/realization/projection_reference_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1207` (Partial inventory descriptions and selected-operation admission)
- IMPLEMENTS → SPEC `specs/sdl/runtime-inventory.md` (Binding partial facts and delegated prerequisites)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/issue-1207-clause-mapping.md`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_listeners.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_listeners_test.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-043-runtime-service-listener-surface.md` (Partial description and complete-endpoint admission amendment)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/issue-1299-clause-mapping.md` (Issue 1299 architecture and clause mapping)

- TESTS → TEST `implementations/tooling/go/cmd/policycheck/main_test.go`
- TESTS → TEST `implementations/tooling/go/governance/pr_body_boundary_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_runtime.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_restore.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/source/keys.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/combine.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/declarations.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_runtime_sensors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/observation_support.go`
- TESTS → TEST `implementations/go/processor/realization/os_evidence_binding_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_selection_test.go`
- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-034-runtime-software-component-inventory.md` (In-band software requirement amendment under ADR-059)
- IMPLEMENTS → GITHUB_ISSUE `1205` (Software requirements, acquisition constraints and shared final-state identity)
- IMPLEMENTS → SPEC `specs/sdl/software-requirements.md` (Generic ownership, version predicates, package compatibility, profiles and evidence separation)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_software.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/software_profiles.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_software.go`
- TESTS → TEST `implementations/go/internal/base/softwareversion/softwareversion_test.go`
- TESTS → TEST `implementations/go/processor/profiles_test.go`
- TESTS → TEST `implementations/go/contract/admission/runtime_limits_test.go`
- TESTS → TEST `implementations/go/processor/realization/compile_test.go`
- TESTS → TEST `implementations/go/processor/planning/profiles_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1205-software-outcomes-remediation.md` (Whole-surface assessment, architecture rationale and repository boundary)

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_normalization.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_admission.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_evaluation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_collections.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_scopes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/constraint_normalization_metadata.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_recursive.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/envelope.go`
- IMPLEMENTS → SPEC `specs/sdl/recursive-realization-constraints.md` (Normative recursive authority, collection, reference, limit, and provenance semantics)
- IMPLEMENTS → SPEC `contracts/schemas/realization-constraints/recursive-realization-constraint-v1.json` (Published recursive realization constraint contract)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1200-mixed-runtime-constraints-preflight.md` (Mixed runtime constraint and portable authority guardrails)

- IMPLEMENTS → GITHUB_ISSUE `1043` (Issue #1043 forwarding-agent realization semantics)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_forwarding.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_evidence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/realization_observation.go`
- IMPLEMENTS → PULL_REQUEST `369` (PR #369 feat(sdl): add runtime inventory surfaces)
- DOCUMENTS → GITHUB_ISSUE `363` (Issue #363 exact runtime filesystem facts must be expressible, not approximated)
- IMPLEMENTS → GITHUB_ISSUE `72` (Explicitness & realization semantics: binding declarations vs processor/backend realization (SEM-218))
- IMPLEMENTS → SPEC `specs/formal/realization/explicitness-and-realization.md` (SEM-218 normative spec: Explicitness And Realization Semantics)
- IMPLEMENTS → SPEC `specs/formal/realization/README.md` (SEM-218 realization-spec domain README)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/explicitness-realization-semantics.md` (SEM-218 implementer-facing companion (non-normative))
- IMPLEMENTS → PULL_REQUEST `163` (docs: add SEM-218 explicitness and realization semantics spec)
- DOCUMENTS → GITHUB_ISSUE `368` (Issue #368 exact container host/security/mount facts must be expressible, not approximated)
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL validation documentation for exact runtime declarations and typed runtime facts)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/limitations.md` (SDL limitations documentation clarifying runtime facts now expressible through typed fields)
- IMPLEMENTS → GITHUB_ISSUE `489` (Issue #489 SEM-218 realization enforcement 1/3: explicitness classifier + substitution-downgrade rule)
- IMPLEMENTS → PULL_REQUEST `529` (PR #529 feat: add explicitness classifier semantics)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-semantic-integrity.md` (Shared semantic integrity explanation updated for SEM-218 explicitness classifier realization)
- TESTS → TEST `implementations/go/processor/manifest_test.go`
- IMPLEMENTS → GITHUB_ISSUE `490` (Issue #490 SEM-218 realization enforcement 2/3: typed compiler emission + planner gate)
- IMPLEMENTS → GITHUB_ISSUE `491` (SEM-218 realization enforcement 3/3 (issue #491))
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-760-sem-218-provenance-preservation-preflight.md` (Issue 760 SEM-218 provenance-preservation architecture preflight)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-539-realization-posture-cascade-preflight.md` (Issue 539 SEM-218 realization-posture cascade architecture preflight)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-985-runtime-configuration-realization-concerns-preflight.md` (Issue 985 runtime-configuration realization-concern architecture preflight)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_additional.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/envelope_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/evaluation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_mounts.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/evaluation_values.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/snapshot.go`
- TESTS → TEST `implementations/go/processor/realization/projection_test.go`
- IMPLEMENTS → GITHUB_ISSUE `985` (Issue #985 lower RuntimeConfiguration dimensions into realization concerns)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_explicitness.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/import_constraints.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/metadata.go`
- IMPLEMENTS → GITHUB_ISSUE `1066` (Portable runtime process-resource-limit realization semantics)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1066-runtime-resource-limits-preflight.md` (Issue 1066 architecture and supported-target inventory)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Portable SDL process-resource-limit authoring guidance)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/source_provenance.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/headers.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_manifest_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_capability_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/manifest.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/provisioning.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/support_process.go`
- IMPLEMENTS → GITHUB_ISSUE `1078` (Complete SEM-218 boundary coverage across RuntimeConfiguration)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1078-runtime-configuration-boundary-coverage-preflight.md` (Complete runtime-field ownership and architecture inventory)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1078-runtime-configuration-boundary-remediation.md` (Issue 1078 implementation and backend-boundary decision)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-847-runtime-package-repositories-preflight.md` (Typed package-repository profile and existing runtime-packages authority boundary)

- DOCUMENTS → GITHUB_ISSUE `1201` (Recursive partial-description design and finite reference model; production semantics unchanged)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-105-recursive-partial-description-semantics.md` (Recursive partial-description production adoption through issue 1204)
- DOCUMENTS → DOCUMENTATION `docs/research/partial-description/semantics.md` (Candidate contract and versioned adoption boundary)
- DOCUMENTS → DOCUMENTATION `docs/research/partial-description/verification.md` (Finite model acceptance matrix and limitations)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1201-recursive-description-semantics-preflight.md` (Architecture and canonical-owner assessment)
- TESTS → TEST `implementations/tooling/go/governance/description_lifecycle_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/partial_description_oracle_test.go`
- TESTS → TEST `implementations/tooling/go/governance/description_lifecycle_oracle_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/realization_offer_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_capability_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/manifest.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/domain.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/validation/sdl_construction.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/projection_budget.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/node_collection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/plan_profiles.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_choices.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/concern.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/prepared_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/prepared_resource_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/execution_policy.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_diagnostics.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/prepared_selection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_requirements.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/profiles.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/resolve.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/support.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_runtime_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_credentials_test.go`
- TESTS → TEST `implementations/go/sdl/node_context_test.go`
- TESTS → TEST `implementations/go/processor/planning/identity_order_internal_test.go`
- TESTS → TEST `implementations/go/contract/admission/plan_profiles_test.go`
- TESTS → TEST `implementations/go/processor/realization/coverage_processor_plan_test.go`
- TESTS → TEST `implementations/go/processor/realization/portable_boundary_test.go`
- TESTS → TEST `implementations/go/processor/planning/preparation_test.go`
- TESTS → TEST `implementations/go/processor/realization/mount_capability_edges_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1204` (Recursive authority through admitted preparation and results)
- IMPLEMENTS → SPEC `specs/sdl/backend-realization-preparation.md`
- IMPLEMENTS → SPEC `specs/sdl/plan-realization-profiles.md`

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/description.go`
- TESTS → TEST `implementations/go/contract/admission/description_test.go`
- TESTS → TEST `implementations/go/contract/admission/constraint_evaluation_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1209` (Typed partial descriptions and explicit selected-fact promotion)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1209-clause-mapping.md`
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/partial-realization-descriptions.md`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_retest_boundary_test.go`
- TESTS → TEST `implementations/go/contract/admission/account_projection_test.go`
- TESTS → TEST `implementations/go/backend/stub/participant_test.go`
- TESTS → TEST `implementations/go/backend/stub/components_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/plans/backend-realization-preparation-v1.json` (backend-realization-preparation-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/plans/plan-realization-profiles-v1.json` (plan-realization-profiles-v1 published schema)
- IMPLEMENTS → GITHUB_ISSUE `298` (Typed descriptor profiles are owned by their field and admitted by the target)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-120-owned-and-admitted-typed-descriptor-profiles.md` (Owned and admitted typed descriptor profiles)
- IMPLEMENTS → SPEC `specs/sdl/profile-selections.md` (Descriptor ownership and admission)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_descriptors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go`
- TESTS → TEST `implementations/go/processor/realization/application_budget_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/substitution_scalar.go` (Render numbers and check their bounds.)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiation_provenance.go` (Check derived fields.)

- TESTS → TEST `implementations/go/sdl/numeric_derivations_test.go` (Check saved numbers. Refuse an old revision.)


- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-2116-numeric-parameter-derivations-design.md` (Define number identity and revisions.)

- IMPLEMENTS → GITHUB_ISSUE `2116` (Keep derived number fields.)
