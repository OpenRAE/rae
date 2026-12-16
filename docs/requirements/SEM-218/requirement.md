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

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_cleanup.py` (Failed inventory keeps authority checks without claiming successful readback)
- TESTS → TEST `implementations/python/tests/test_issue_1805_open_concern_disclosure.py` (Omitted open reports fail through compiled, portable, and runtime boundaries)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1805-open-concern-disclosure-design.md` (Explicit open readback and failed inventory architecture)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/backend_node_provenance.py` (Shared backend-introduced node concern provenance)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/prepared_node_provenance.py` (Prepared membership concern and dedicated realization disclosure)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_apply_results.py` (Accepted runtime ledger assembly and provenance preservation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_node_defaults.py` (Typed default comparison preserves supplied concern values and closed authority)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/artifact_requirements.py` (Artifact satisfaction contracts use neutral base primitives)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/artifact_requirement_contract.py` (Artifact satisfaction contracts use neutral base primitives)
- TESTS → TEST `implementations/python/tests/test_issue_1697_preparation_provenance.py` (Prepared addition provenance, failure, lifecycle, persistence and native proposal integrity)
- TESTS → TEST `implementations/python/tests/test_issue_1099_compiler_explicitness_performance.py` (Explicitness snapshot preserves runtime and plan semantics with one reconstruction)
- TESTS → TEST `implementations/python/tests/test_issue_1697_preparation_reporting.py` (First-party preparation with materialization, descendant reporting, refresh and deletion)
- TESTS → TEST `implementations/python/tests/test_issue_1697_prepared_artifact_provenance.py` (Prepared artifact disclosure retains satisfaction checks)
- TESTS → TEST `implementations/python/tests/test_issue_1362_runtime_imports.py` (Artifact carriers remain importable before the contract facade)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1697-prepared-provenance-design.md` (Prepared provenance architecture, security and data flows)

- TESTS → TEST `implementations/python/tests/test_issue_1653_cloud_lifecycle.py` (Cloud constraints, observation separation and unsupported execution)

- TESTS → TEST `implementations/python/tests/runtime_descendant_fixtures.py`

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
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/materialization_provenance.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/materialization_attestation.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/materialization.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/materialization_inventory.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/planned_realization_constraint.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/materialization.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/materialization_admission.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/materialization_inventory.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/materialization_lineage.py`
- TESTS → TEST `implementations/python/tests/test_backend_manifest.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_admission.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_bounds.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_contracts.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_durability.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_http.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_inventory_provenance.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_runtime_descendants.py`
- TESTS → TEST `implementations/python/tests/test_issue_1649_supervised_inventory.py`
- IMPLEMENTS → SPEC `specs/formal/runtime-contracts/backend-result-admission.md`

- TESTS → TEST `implementations/python/tests/test_issue_1638_credential_realization_observations.py` (Observed OPEN, constrained and EXACT values with account credentials)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/parameter_derivations.py` (Public typed parameter derivations and finite interpolation images)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_phase_base.py` (Immutable phase records and JSON scalar equality)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_scenario_instantiation.py` (Selected output and whole-field provenance admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/_provenance.py` (Namespaced portable derivation evidence)
- TESTS → TEST `implementations/python/tests/test_issue_1481_parameter_authority.py` (Configurable runtime strings, safe mailbox interpolation and runtime non-approximation)

- IMPLEMENTS → GITHUB_ISSUE `1237` (Canonical source sufficiency at substrate admission boundaries)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_compute_substrate.py` (Independent scope and exact-source runtime admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_operational_observation.py` (Authoritative native readback and prior-disclosure reuse)
- TESTS → TEST `implementations/python/tests/test_issue_1237_source_sufficiency.py` (Substrate binding, runtime source matching, and reuse regressions)

- TESTS → TEST `implementations/python/tests/test_issue_1206_review_regressions.py` (Unknown replication remains knowledge while private identities retain exact matching)

- TESTS → TEST `implementations/python/tests/test_issue_1207_policy_ownership.py` (Bounded ownership of the partial-inventory contract delivery)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_app_authorization.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_database.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_datastore.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_orchestration.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_relationships.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_runtime_orchestration.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_runtime_app_authorization.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_runtime_datastore.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_runtime_forwarding_agent.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_runtime_orchestration.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_sdl_models.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_inventory.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_issue_1207_description_lifecycle.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_issue_1207_partial_descriptions.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_issue_1207_profile_admission.py` (Partial-description binding and admission boundary)
- TESTS → TEST `implementations/python/tests/test_issue_1207_recursive_inventory.py` (Partial-description binding and admission boundary)
- IMPLEMENTS → GITHUB_ISSUE `1207` (Partial inventory descriptions and selected-operation admission)
- IMPLEMENTS → SPEC `specs/sdl/runtime-inventory.md` (Binding partial facts and delegated prerequisites)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/issue-1207-clause-mapping.md`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_listeners.py` (Partial listener facts and supplied-contradiction boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_runtime_listeners.py` (Presence-aware listener reference agreement)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_runtime_services.py` (Listener semantic-validation integration)
- TESTS → TEST `implementations/python/tests/test_issue_1299_partial_listeners.py` (Partial listener presence, realization, publication, and SSH-boundary regressions)
- TESTS → TEST `implementations/python/tests/test_runtime_service_listeners.py` (Listener shape and semantic-reference regressions)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-043-runtime-service-listener-surface.md` (Partial description and complete-endpoint admission amendment)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/issue-1299-clause-mapping.md` (Issue 1299 architecture and clause mapping)

- TESTS → TEST `implementations/python/tests/test_pr_body_guard.py` (Ancillary delivery-policy repair: preserve post-merge verification before requirement-backed issue closure; not software semantics)
- TESTS → TEST `implementations/python/tests/test_pr_body_policy_migration.py` (Ancillary delivery-policy migration: execute only the pinned replacement of the exact legacy guard)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_typed_runtime_projection.py` (Comparison-only repository-reference sets with native snapshot values)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_mapping_key_analyzer.py` (Preserve typed profile JSON key identity)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_mapping_scopes.py` (Separate profile data from structural SDL keys)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/parser.py` (Preserve authored profile data during normalization)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_nodes_infra_network.py` (Apply existing architecture checks to canonical exact-package refinements)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_operational_verification.py` (Keep software constraints independent of unrequested observation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_observation_admission.py` (Claim-specific scope and optional exact-source admission)
- TESTS → TEST `implementations/python/tests/test_issue_1077_os_identity_realization.py` (Operating-system corroboration with an unconstrained evidence source)
- TESTS → TEST `implementations/python/tests/test_issue_1212_observation_demand.py` (Operational corroboration remains separate from experimental observation demand)
- TESTS → TEST `implementations/python/tests/test_formal_semantic_validation.py` (Replay unchanged claim boundaries and exact compiler deviations)
- TESTS → TEST `implementations/python/tests/test_specification_coverage.py` (Replay the existing coverage protocol against current software semantics)
- TESTS → TEST `implementations/python/tests/test_issue_989_versioned_evidence.py` (Reject stale current captures while preserving historical evidence)
- TESTS → TEST `implementations/python/tests/test_issue_1205_repository_governance.py` (Constrain ownership to generic semantics and required evidence)
- TESTS → TEST `implementations/python/tests/test_dsl_437_benign_participant_execution.py` (Deterministic pause/resume pacing regression repaired during completion verification)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-034-runtime-software-component-inventory.md` (In-band software requirement amendment under ADR-059)
- IMPLEMENTS → GITHUB_ISSUE `1205` (Software requirements, acquisition constraints and shared final-state identity)
- IMPLEMENTS → SPEC `specs/sdl/software-requirements.md` (Generic ownership, version predicates, package compatibility, profiles and evidence separation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_software.py` (Independent presence and application/package constraints on the canonical component owner)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_software_profiles.py` (Pinned software profile and explicit package-reference authoring)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_software_repositories.py` (Shared repository/trust identity, presence and reference consistency)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/software_versions.py` (Pure bounded named version relations and honest unsupported outcomes)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/software_constraints.py` (Conjunctive exact, range and explicitly linked package coordinates)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/software_profiles.py` (Software profile carriage through the incumbent plan host and inherited closure)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/software_identity.py` (Legacy package identity and joint returned-reference validation)
- TESTS → TEST `implementations/python/tests/test_issue_1205_software_versions.py` (Version ordering, range boundaries, distinct versions and unsupported composition)
- TESTS → TEST `implementations/python/tests/test_issue_1205_software_carriage.py` (Portable plan/result constraints, presence and support admission)
- TESTS → TEST `implementations/python/tests/test_issue_1205_software_profiles.py` (Private route carriage, inherited profile openness, package correspondence and insecure descriptions)
- TESTS → TEST `implementations/python/tests/test_issue_1205_refinement_ownership.py` (Every valid and invalid owner/purpose pairing across runtime, parser/compiler and published schemas)
- TESTS → TEST `implementations/python/tests/test_issue_1205_repository_state.py` (Shared identities, final absence and dangling returned-reference rejection)
- TESTS → TEST `implementations/python/tests/test_issue_1205_package_identity.py` (Exact-package refinement compatibility, architecture identity and joint coordinate admission)
- TESTS → TEST `implementations/python/tests/test_issue_1205_kali_ladder.py` (Inherited freedom, exact tools and optional-if-present conformance)
- TESTS → TEST `implementations/python/tests/test_issue_1205_software_reporting.py` (Selected description depth without unrequested acquisition telemetry or retention/export)
- TESTS → TEST `implementations/python/tests/test_issue_1205_profile_execution.py` (Installed application/package correspondence rejects incompatible completion before effects)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1205-software-outcomes-remediation.md` (Whole-surface assessment, architecture rationale and repository boundary)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/__init__.py` (Public owner and compatibility facade for realization authority)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_models.py` (Versioned recursive authority, closure, collection, reference, provenance, and limit contracts)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_evaluation.py` (Bounded recursive conformance evaluation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_evaluation_context.py` (Shared bounded evaluation context and effective-closure resolution)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_evaluation_collections.py` (Keyed-collection and sequence conformance evaluation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_scopes.py` (Closure overlays across materialized, additional, delegated, keyed, and sequence paths)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_limits.py` (Shared structural and metadata work admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_normalization.py` (Concise literal and stable-identity normalization)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_normalization_scopes.py` (Source-index to semantic-identity scope normalization)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_composition.py` (Canonical composition and structural refinement)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_compatibility.py` (Lossless legacy conversion boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_compatibility_upgrade_leaf.py` (Legacy leaf upgrade and compatibility-closure helpers)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_compatibility_downgrade_helpers.py` (Lossless recursive-to-legacy projection helpers)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/bounded_domains.py` (Nullable scalar-domain support for recursive realization constraints)
- IMPLEMENTS → SPEC `specs/sdl/recursive-realization-constraints.md` (Normative recursive authority, collection, reference, limit, and provenance semantics)
- IMPLEMENTS → SPEC `contracts/schemas/realization-constraints/recursive-realization-constraint-v1.json` (Published recursive realization constraint contract)
- TESTS → TEST `implementations/python/tests/test_issue_1203_recursive_normal_form.py` (Nested authority, presence, collections, references, limits, refinement, and abstract-model acceptance coverage)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_structure.py` (Authored leaf and scoped collection lowering for mixed runtime constraints)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_concern_explicitness.py` (Concern-owned leaf selection with non-authoritative aggregate support summaries)
- TESTS → TEST `implementations/python/tests/test_issue_1200_mixed_runtime_constraints.py` (Admitted apply, serialized authority, exact siblings, delegated packages, unknown observations and numeric DNS identity)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1200-mixed-runtime-constraints-preflight.md` (Mixed runtime constraint and portable authority guardrails)

- IMPLEMENTS → GITHUB_ISSUE `1043` (Issue #1043 forwarding-agent realization semantics)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_forwarding_agent.py` (Forwarding-agent ownership-role model)
- TESTS → TEST `implementations/python/tests/test_issue_1043_forwarding_agent_posture.py` (Forwarding-agent ownership and evidence-binding tests)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_evidence_requirements.py` (Evidence-plane validation for forwarding-agent ownership roles)
- TESTS → TEST `implementations/python/tests/test_issue_1043_realization_corroboration.py` (Forwarding-agent realization corroboration tests)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_observation.py` (Value-free runtime realization observation disclosure)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/apparatus.py` (Typed realization observation capabilities)
- IMPLEMENTS → PULL_REQUEST `369` (PR #369 feat(sdl): add runtime inventory surfaces)
- DOCUMENTS → GITHUB_ISSUE `363` (Issue #363 exact runtime filesystem facts must be expressible, not approximated)
- IMPLEMENTS → GITHUB_ISSUE `72` (Explicitness & realization semantics: binding declarations vs processor/backend realization (SEM-218))
- IMPLEMENTS → SPEC `specs/formal/realization/explicitness-and-realization.md` (SEM-218 normative spec: Explicitness And Realization Semantics)
- IMPLEMENTS → SPEC `specs/formal/realization/README.md` (SEM-218 realization-spec domain README)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/explicitness-realization-semantics.md` (SEM-218 implementer-facing companion (non-normative))
- IMPLEMENTS → PULL_REQUEST `163` (docs: add SEM-218 explicitness and realization semantics spec)
- DOCUMENTS → GITHUB_ISSUE `368` (Issue #368 exact container host/security/mount facts must be expressible, not approximated)
- TESTS → TEST `implementations/python/tests/test_runtime_models.py` (Runtime compiler tests requiring exact declared runtime facts and clean diagnostics)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (SDL validation documentation for exact runtime declarations and typed runtime facts)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/limitations.md` (SDL limitations documentation clarifying runtime facts now expressible through typed fields)
- IMPLEMENTS → GITHUB_ISSUE `489` (Issue #489 SEM-218 realization enforcement 1/3: explicitness classifier + substitution-downgrade rule)
- IMPLEMENTS → PULL_REQUEST `529` (PR #529 feat: add explicitness classifier semantics)
- TESTS → TEST `implementations/python/tests/test_sem_218_explicitness.py` (SEM-218 explicitness classifier and substitution downgrade regression tests)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-semantic-integrity.md` (Shared semantic integrity explanation updated for SEM-218 explicitness classifier realization)
- TESTS → TEST `implementations/python/tests/test_sem_218_realization.py` (SEM-218 part-2 tests: compiler emission class preservation + planner realization gate)
- IMPLEMENTS → GITHUB_ISSUE `490` (Issue #490 SEM-218 realization enforcement 2/3: typed compiler emission + planner gate)
- TESTS → TEST `implementations/python/tests/test_sem_218_runtime_realization.py` (SEM-218 runtime gate + provenance tests (Execution/Observation rows))
- IMPLEMENTS → GITHUB_ISSUE `491` (SEM-218 realization enforcement 3/3 (issue #491))
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-760-sem-218-provenance-preservation-preflight.md` (Issue 760 SEM-218 provenance-preservation architecture preflight)
- TESTS → TEST `implementations/python/tests/test_sem_218_realization_designation.py` (SEM-218 scoped realization posture cascade, planner gate, and provenance regression tests)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-539-realization-posture-cascade-preflight.md` (Issue 539 SEM-218 realization-posture cascade architecture preflight)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-985-runtime-configuration-realization-concerns-preflight.md` (Issue 985 runtime-configuration realization-concern architecture preflight)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_stateful_resource_references.py` (Runtime mount and stateful-resource destination conflict enforcement)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_requirements.py` (RuntimeConfiguration lowering into typed SEM-218 realization requirements)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/__init__.py` (Public planner realization disclosure and snapshot sanitization surface)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/core.py` (Planner materialization and reconciliation of runtime realization requirements)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/operations.py` (Deterministic planner operations for realization concern reconciliation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/ordering.py` (Ordering rules for realization concern plan operations)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization.py` (SEM-218 runtime realization disclosure and safe observation integration)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_concern_observations.py` (Strict observed realization-concern contracts and commitment validation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_concern_projections.py` (Canonical safe projections for runtime realization concerns)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_concerns.py` (Canonical runtime realization concern descriptor registry)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_runtime_evaluation.py` (Runtime realization comparison and mismatch evaluation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_snapshot_sanitization.py` (Safe backend realization snapshot sanitization)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_calls.py` (Backend realization observation sanitization and disclosure enforcement)
- TESTS → TEST `implementations/python/tests/test_issue_985_realization_projection.py` (Issue 985 canonical realization projection and sanitization tests)
- TESTS → TEST `implementations/python/tests/test_issue_985_runtime_observation_contract.py` (Issue 985 strict runtime observation contract tests)
- TESTS → TEST `implementations/python/tests/test_issue_985_runtime_realization_concerns.py` (Issue 985 compiler, planner, and backend realization concern tests)
- IMPLEMENTS → GITHUB_ISSUE `985` (Issue #985 lower RuntimeConfiguration dimensions into realization concerns)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/__init__.py` (Semantic validation hook for SEM-218 explicitness classification diagnostics)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_configuration.py` (Exact node-scoped runtime declaration aggregation and duplicate validation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_filesystem.py` (Typed runtime filesystem facts with exact path, ownership, mode, digest, and sensitivity fields)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_container.py` (Typed runtime container host, security, and health declarations)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/explicitness.py` (SEM-218 exact, constrained, and open explicitness classifier)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/scenario.py` (Scenario explicitness metadata surface for downstream consumers)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/instantiate.py` (Instantiation path preserving authored explicitness through variable substitution)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_capability_constraints.py` (Finite-domain realization constraints retained during instantiation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/models/runtime_model.py` (RuntimeModel realization requirement metadata field)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/runtime_state.py` (SEM-218 realization provenance ledger on runtime snapshots)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/realization_designation.py` (SEM-218 scoped realization designation cascade and canonical scope resolution)
- IMPLEMENTS → GITHUB_ISSUE `1066` (Portable runtime process-resource-limit realization semantics)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1066-runtime-resource-limits-preflight.md` (Issue 1066 architecture and supported-target inventory)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Portable SDL process-resource-limit authoring guidance)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/nodes.py` (Node-scoped runtime process-limit phase participation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/phase_contracts.py` (Process-limit constraint provenance across SDL phases)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_resource_limits.py` (Portable process-resource-limit authoring model)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_core.py` (Process-limit semantic validation integration)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_runtime_process_limits.py` (Process-limit selector and cross-reference validation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/manifest.py` (Backend manifest process-limit capability publication)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/process_resource_limits.py` (Manifest adapter for typed process-limit capability domains)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/__init__.py` (Public process-limit contract facade)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/_exports.py` (Process-limit contract exports)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/capabilities.py` (Process-limit capability contract model)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/vocabulary.py` (Governed process-limit resource and scope vocabulary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_envelope.py` (Selected-configuration binding for typed process-limit capability domains)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/provisioning.py` (Supplied concern presence and process-limit provenance compilation)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_process_limits.py` (Typed process-limit admission and constraint semantics)
- TESTS → TEST `implementations/python/tests/test_issue_1066_runtime_resource_limits.py` (Absent, exact, constrained, open, unsupported, substituted, excess, and evidence conformance)
- IMPLEMENTS → GITHUB_ISSUE `1078` (Complete SEM-218 boundary coverage across RuntimeConfiguration)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1078-runtime-configuration-boundary-coverage-preflight.md` (Complete runtime-field ownership and architecture inventory)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1078-runtime-configuration-boundary-remediation.md` (Issue 1078 implementation and backend-boundary decision)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_runtime_concern_profiles.py` (Executable RuntimeConfiguration ownership and enforcement inventory)
- TESTS → TEST `implementations/python/tests/test_issue_1078_runtime_boundary_coverage.py` (Complete runtime concern, posture, closure, observation, and secret conformance)
- TESTS → TEST `implementations/python/tests/test_issue_1206_runtime_vocabularies.py` (Private resource identity preserves partial grant knowledge without weakening closed grant effects)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-847-runtime-package-repositories-preflight.md` (Typed package-repository profile and existing runtime-packages authority boundary)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/runtime_packages.py` (Closed, pinned APT repository profile within the runtime-packages concern)
- TESTS → TEST `implementations/python/tests/test_issue_847_runtime_package_repositories.py` (Repository validation, compilation, projection, schema, and compatibility coverage)

- DOCUMENTS → GITHUB_ISSUE `1201` (Recursive partial-description design and finite reference model; production semantics unchanged)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-105-recursive-partial-description-semantics.md` (Recursive partial-description production adoption through issue 1204)
- DOCUMENTS → DOCUMENTATION `docs/research/partial-description/semantics.md` (Candidate contract and versioned adoption boundary)
- DOCUMENTS → DOCUMENTATION `docs/research/partial-description/verification.md` (Finite model acceptance matrix and limitations)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1201-recursive-description-semantics-preflight.md` (Architecture and canonical-owner assessment)
- IMPLEMENTS → CODE_FILE `implementations/python/research/partial_description.py` (Finite design oracle for explicit constraints, delegation and scoped closure; not production enforcement)
- IMPLEMENTS → CODE_FILE `implementations/python/research/description_lifecycle.py` (Finite lifecycle and abstract-execution design examples)
- TESTS → TEST `implementations/python/tests/test_issue_1201_partial_description.py` (Finite composition, delegation and quantifier counterexamples)
- TESTS → TEST `implementations/python/tests/test_issue_1201_description_lifecycle.py` (Version, knowledge, reporting and data-demand design checks)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_realization_envelope_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/realization_envelope.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/backend_manifest.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/protocols.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/_domain_profile_contracts.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/_domain_profile_schema_identity.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/compute_substrate.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/backend_preparation.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/schema_contributions.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/realization_plans.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/schema_constraints.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/schema_contributions.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/snapshot_entry.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/manifest_authority.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/plan_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/planning.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_collections.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/realization_preparation.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_profiles.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_binding.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_common.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_normalization_overlays.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/pipeline.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_compute_substrate.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_deferred_constraints.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_recursive_constraints.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_scalar_sets.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/realization_value_domains.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/models/resources.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/operating_system_capability_domains.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/prepared_node_admission.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/prepared_node_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/prepared_node_semantics.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/prepared_node_support.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_authority.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_authority_materialization.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_collections.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_constraint_views.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_preparation.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/realization_profiles.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_apparatus_defaults.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_requirement.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_runtime_common.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_specialized_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_support.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/semantics/realization_typed_runtime_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_preparation.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_profiles.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_realization_authority.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_models.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_plan_authorization.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_snapshots.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/observation_admission.py`
- TESTS → TEST `implementations/python/tests/test_issue_1067_resolved_realization_authority.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_backend_preparation.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_collection_lifecycle.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_nested_domains.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_preparation_admission.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_preparation_contract.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_preparation_os.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_prepared_credentials.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_prepared_node_admission.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_prepared_node_semantics.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_prepared_sequence.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_profile_carrier.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_profile_offline.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_recursive_carriage.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_recursive_defaults.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_recursive_environment.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_reference_profiles.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_resource_collections.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_safe_presence.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_specialized_constraints.py`
- TESTS → TEST `implementations/python/tests/test_issue_1204_substrate_handoff.py`
- IMPLEMENTS → GITHUB_ISSUE `1204` (Recursive authority through admitted preparation and results)
- IMPLEMENTS → SPEC `specs/sdl/backend-realization-preparation.md`
- IMPLEMENTS → SPEC `specs/sdl/plan-realization-profiles.md`

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/realization_descriptions.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/description_projection.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/_description_assertions.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/description_promotion.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/description_reporting.py`
- TESTS → TEST `implementations/python/tests/test_issue_1209_descriptions.py`
- TESTS → TEST `implementations/python/tests/test_issue_1209_description_relations.py`
- TESTS → TEST `implementations/python/tests/test_issue_1209_description_lifecycle.py`
- IMPLEMENTS → GITHUB_ISSUE `1209` (Typed partial descriptions and explicit selected-fact promotion)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1209-clause-mapping.md`
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/partial-realization-descriptions.md`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/experiment_evidence.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/observation_reporting.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/observation_execution.py`
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/observation_results.py`
- TESTS → TEST `implementations/python/tests/test_issue_1209_policy_ownership.py`
- TESTS → TEST `implementations/python/tests/test_specification_coverage.py` (Replay of source-bound semantic evidence after description contract changes)
- TESTS → TEST `implementations/python/tests/test_formal_semantic_validation.py` (Replay of source-bound semantic evidence after description contract changes)
- TESTS → TEST `implementations/python/tests/test_issue_989_versioned_evidence.py` (Source-bound capture provenance and strict supported-release regression checks)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/description_coverage.py` (Shared requested and authored coverage matching)
- TESTS → TEST `implementations/python/tests/test_issue_1209_description_review.py` (Coverage, ownership, provenance and protection review regressions)
- TESTS → TEST `implementations/python/tests/test_issue_1209_description_profiles.py` (Coverage, ownership, provenance and protection review regressions)
- TESTS → TEST `implementations/python/tests/test_issue_1209_description_evidence.py` (Effective provenance and complete evidence-reference identity)
- TESTS → TEST `implementations/python/tests/test_specification_coverage_units.py` (Independent evidence arithmetic and integrity fixtures)
- TESTS → TEST `implementations/python/tests/test_formal_semantic_validation_review.py` (Replay, provenance and anti-fabrication evidence controls)
- TESTS → TEST `implementations/python/tests/evidence_test_fixtures.py` (Isolated shared evidence fixtures)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/profile_selections.py`
- TESTS → TEST `implementations/python/tests/test_issue_1208_profile_boundaries.py`
- TESTS → TEST `implementations/python/tests/test_issue_1208_self_review.py`
- TESTS → TEST `implementations/python/tests/test_issue_1208_overcap.py`
- TESTS → TEST `implementations/python/tests/test_stub_backend_provenance.py` (Runtime-recorded realization provenance on the stub target)
- IMPLEMENTS → SPEC `contracts/schemas/plans/backend-realization-preparation-v1.json` (backend-realization-preparation-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/plans/plan-realization-profiles-v1.json` (plan-realization-profiles-v1 published schema)
- IMPLEMENTS → GITHUB_ISSUE `298` (Typed descriptor profiles are owned by their field and admitted by the target)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-120-owned-and-admitted-typed-descriptor-profiles.md` (Owned and admitted typed descriptor profiles)
- IMPLEMENTS → SPEC `specs/sdl/profile-selections.md` (Descriptor ownership and admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/descriptor_profiles.py` (Descriptor host table, owner validation and target admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_sections.py` (Descriptor owner validation pass)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/_profiles.py` (Descriptor owners renamed with their declaration on import)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/descriptor_profiles.py` (Planning refusal of unadmitted descriptor profiles)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/manager_plan_admission.py` (Runtime refusal of unadmitted descriptor profiles)
- TESTS → TEST `implementations/python/tests/test_issue_298_descriptor_profiles.py` (Descriptor owner, composition, planning and runtime admission)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/realization_structure/_scope_index.py` (Budgeted evaluation-local scope lookup)
- TESTS → TEST `implementations/python/tests/test_issue_1759_runtime_constraint_budget.py` (Default-budget application conformance and finite scope work)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/substitution_scalar.go` (Render numbers and check their bounds.)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiation_provenance.go` (Check derived fields.)

- TESTS → TEST `implementations/go/sdl/numeric_derivations_test.go` (Check saved numbers and their revision.)

- TESTS → TEST `implementations/python/tests/test_issue_2116_numeric_derivations.py` (Check saved numbers, finite choices and typed values.)

- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-2116-numeric-parameter-derivations-design.md` (Define number identity and revisions.)

- IMPLEMENTS → GITHUB_ISSUE `2116` (Keep derived number fields.)

- TESTS → TEST `implementations/go/internal/parity/corpus_test.go` (Check old revision refusals.)
