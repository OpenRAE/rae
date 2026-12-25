# SDL activation source index

This index describes `7dbfca0e7b2a90152bf8ed059f4381070d4ec4a2`.
The [design](issue-1804-sdl-activation-design.md) gives the interfaces and the limits of each group.

## Tool owners

Each path starts at `tools/`. Each name has the suffix `.py`.
A group includes its package markers and its support files.

### Migration comparison (45)

```text
parity_authoring_layout
parity_authoring_vectors
parity_capability_authority
parity_compiled_resources
parity_concern_registry
parity_contract_models
parity_contract_seals
parity_corpus
parity_experiment_factories
parity_experiment_projections
parity_format_bytes
parity_full_admission
parity_governance_references
parity_guest_clock
parity_inputs
parity_instantiation_vectors
parity_language_vectors
parity_mcp_session
parity_migration_vectors
parity_model_references
parity_module_policy_vectors
parity_module_vectors
parity_observers
parity_primitives
parity_realization_references
parity_records
parity_regressions
parity_rewrite_vectors
parity_runtime_experiment
parity_safe_state
parity_sdl_comparison
parity_sdl_constructors
parity_sdl_field_patterns
parity_sdl_field_rules
parity_sdl_union_labels
parity_shared
parity_shared_rule_vectors
parity_source_vectors
parity_storage
parity_stub_manifest
parity_support
parity_surfaces
parity_transformation_vectors
parity_trial_compiler
parity_trial_references
```

### License evaluation (4)

```text
license_grants
license_inventory
license_policy
license_runtime
```

### Package closure (5)

```text
python_closure
python_closure_profiles
python_closure_wheelhouse
tooling_artifact_policy_python
tooling_artifact_policy_python_profiles
```

### Release admission (10)

```text
consumer_verification
evidence_bundle_index
release_evidence
release_evidence_admission
release_evidence_documents
release_evidence_publication
release_evidence_sbom
release_evidence_verifier
release_evidence_workflows
release_managed_source
```

### Tool policy (11)

```text
check_tooling_artifact_policy
tooling_artifact_policy_actions
tooling_artifact_policy_artifacts
tooling_artifact_policy_common
tooling_artifact_policy_container
tooling_artifact_policy_devcontainer
tooling_artifact_policy_discovery
tooling_artifact_policy_oci
tooling_artifact_policy_selectors
tooling_artifact_selection
tooling_policy_gate
```

### Tool acquisition (19)

```text
bootstrap_profile
bounded_tool_process
debian_tree_decoder
devcontainer_image
devcontainer_setup
direct_launch
gitleaks_tool
maintained_client_acquisition
osv_scanner_tool
tool_versions
tooling_installed_tree
tooling_oci_selection
vale_tool
verified_tool_installation
verified_tree_archive
verified_tree_installation
verified_tree_manifest
verified_tree_validation
z3_tool
```

### Proof and crossing (4)

```text
check_participant_opacity_proof
isabelle_sandbox
isabelle_tool
mcrl2_tool
```

### Research captures (74)

```text
check_behavioral_relation_claims
check_dsl_language_evaluation
check_example_library
check_formal_semantic_validation
check_related_work_comparison
check_scientific_scenario_completeness
check_sdl_catalog_parity
check_sdl_lineage
check_semantic_coverage
check_specification_coverage
dsl_language_evaluation/__init__
dsl_language_evaluation/_analysis
dsl_language_evaluation/_claim_strata
dsl_language_evaluation/_claims
dsl_language_evaluation/_keys
dsl_language_evaluation/_measures
dsl_language_evaluation/_protocol
dsl_language_evaluation/_protocol_plans
dsl_language_evaluation/_shape
dsl_language_evaluation/_snapshot
dsl_language_evaluation/_snapshot_completion
dsl_language_evaluation/_snapshot_execution
example_library_checks
formal_semantic_validation/__init__
formal_semantic_validation/_analysis
formal_semantic_validation/_archival_invariants
formal_semantic_validation/_archival_shape
formal_semantic_validation/_baseline
formal_semantic_validation/_bundle
formal_semantic_validation/_claims
formal_semantic_validation/_corpus
formal_semantic_validation/_loading
formal_semantic_validation/_production
formal_semantic_validation/_protocol
formal_semantic_validation/_release_revisions
formal_semantic_validation/_releases
formal_semantic_validation/_replay
formal_semantic_validation/_retest
formal_semantic_validation/_retest_header
formal_semantic_validation/_retest_participants
formal_semantic_validation/_satisfiability
formal_semantic_validation/_shape
formal_semantic_validation/_snapshot
formal_semantic_validation/_supplement_loading
formal_semantic_validation/_types
related_work_comparison/__init__
related_work_comparison/analysis
related_work_comparison/evidence
related_work_comparison/protocol
related_work_comparison/publication
research_capture
research_evidence
sdl_catalog_parity/__init__
sdl_catalog_parity/_checks
sdl_catalog_parity/_expectations_1
sdl_catalog_parity/_expectations_2
sdl_catalog_parity/_expectations_3
sdl_catalog_parity/_expectations_4
sdl_catalog_parity/_expectations_cloud
sdl_catalog_parity/_expected
sdl_catalog_parity/_model_paths
sdl_catalog_parity/_paths
sdl_catalog_parity/_prose_checks
sdl_catalog_parity/_registry
sdl_catalog_parity/_rows
specification_coverage/__init__
specification_coverage/_analysis
specification_coverage/_artifacts
specification_coverage/_baseline
specification_coverage/_keys
specification_coverage/_primitives
specification_coverage/_protocol
specification_coverage/_protocol_concepts
specification_coverage/_snapshot
```

### Documentation (4)

```text
check_public_docs
documentation_tools
public_docs_guard
public_docs_markup
```

### Architecture and generation (7)

```text
check_generated_schemas
check_go_module_inventory
design_acceptance
design_wiring
generate_contract_schemas
generate_python_closures
generate_python_closures_locks
```

### Verification graph (15)

```text
__init__
ci_latency_report
nox_support/__init__
nox_support/compatibility_lanes
nox_support/config
nox_support/graph
nox_support/hygiene_files
nox_support/machine_check_lane
nox_support/policy_lanes
nox_support/runner
nox_support/test_lanes
parallel_verification
pytest_shard
pytest_shard_plugin
verification_plan
```

### Governance (59)

```text
assurance_policy/__init__
assurance_policy/classification
assurance_policy/documents
assurance_policy/fulfillment
assurance_policy/levels
authority_boundary/__init__
authority_boundary/drift
authority_boundary/manifest
authority_boundary/tree
check_adr_immutability
check_agent_guidance
check_assurance_policy
check_atlas_tactic_vocabulary
check_attack_tactic_vocabulary
check_authority_boundary
check_autonomous_behavior_vocabularies
check_concept_authority_governance
check_contract_requirement_tracing
check_deprecation_lifecycle
check_identity_cutover
check_json_artifacts
check_merge_queue_policy
check_nist_csf_defensive_vocabulary
check_pr_body
check_pr_title
check_project_positioning
check_repo_policy
check_requirement_governance
check_schema_coverage
check_schema_publication
policy/__init__
policy/adr
policy/checker_cli
policy/class_ancestry
policy/common
policy/conftest_tool
policy/function_imports
policy/hidden_imports
policy/import_boundaries
policy/import_cycles
policy/import_graph
policy/private_imports
policy/private_members
policy/record_shape
policy/repo_policy
policy/repository_requirements
policy/requirement_governance
policy/requirement_scope
policy/source_index
policy/structural_baseline
policy/structural_ratchet
pr_body_issue_scope
requirement_context
schema_coverage/__init__
schema_coverage/_classify
schema_coverage/_declaration
schema_coverage/_evidence
schema_coverage/_keys
vocabulary_snapshots
```

## Records with language references

The search includes paths, commands, prose, schema examples and historical records.
A match does not give permission to change a published record.
The search ignores letter case. It uses this Git expression.

```text
git grep -ilE 'python|\.py\b|\bnox\b|uv run|pytest|pre-commit run' 7dbfca0e7b -- docs/requirements docs/governance docs/decisions/adrs contracts specs tools/policy .github .claude .gc AGENTS.md .ground-control.yaml
```

### `docs/requirements/` (204)

```text
ACT-601 ACT-602 ACT-603 ACT-604 ACT-605 ACT-606 ACT-607 ACT-608
ACT-609 ACT-610 ACT-611 ACT-612 ACT-614 ACT-617 ACT-618 ACT-619
ACT-620 ACT-622 ACT-623 API-401 API-402 API-403 API-404 API-405
API-406 API-407 API-408 API-409 API-410 API-411 API-412 API-413
API-414 API-419 API-420 API-422 API-423 API-424 ASR-501 ASR-502
ASR-503 ASR-504 ASR-505 ASR-506 ASR-511 ASR-512 ASR-513 ASR-514
ASR-516 ASR-517 ASR-519 ASR-525 ASR-526 ASR-527 ASR-530 ASR-532
ASR-534 ASR-535 ASR-536 ASR-537 ASR-538 AUT-801 AUT-804 AUT-805
AUT-806 AUT-807 AUT-809 AUT-810 AUT-811 DOC-928 DSL-100 DSL-101
DSL-102 DSL-103 DSL-104 DSL-105 DSL-106 DSL-107 DSL-108 DSL-109
DSL-111 DSL-112 DSL-113 DSL-114 DSL-115 DSL-116 DSL-117 DSL-118
DSL-120 DSL-123 DSL-124 DSL-125 DSL-129 DSL-130 DSL-131 DSL-132
DSL-133 DSL-134 DSL-135 DSL-136 DSL-137 DSL-138 DSL-139 DSL-140
DSL-141 DSL-142 DSL-434 DSL-435 DSL-436 DSL-437 DSL-438 EXP-701
EXP-702 EXP-703 EXP-704 EXP-705 EXP-706 EXP-707 EXP-708 EXP-709
EXP-710 EXP-712 EXP-715 EXP-718 EXP-719 EXP-720 EXP-722 EXP-731
EXP-732 EXP-733 EXP-736 GOV-866 GOV-901 GOV-902 GOV-903 GOV-904
GOV-913 GOV-917 GOV-918 GOV-919 GOV-920 GOV-921 GOV-922 GOV-928
GOV-941 GOV-942 MOD-001 MOD-884 REP-002 REP-004 RUN-300 RUN-301
RUN-302 RUN-303 RUN-304 RUN-305 RUN-306 RUN-307 RUN-308 RUN-310
RUN-311 RUN-313 RUN-315 RUN-316 RUN-317 RUN-318 RUN-319 RUN-320
SCE-002 SCE-003 SCE-004 SCE-006 SCE-007 SEM-200 SEM-201 SEM-202
SEM-203 SEM-204 SEM-205 SEM-206 SEM-207 SEM-208 SEM-209 SEM-210
SEM-211 SEM-212 SEM-213 SEM-214 SEM-215 SEM-216 SEM-217 SEM-218
SEM-219 SEM-220 SEM-222 SEM-224 SEM-225 SEM-226 SEM-230 SEM-231
SEM-232 SEM-233 SEM-234 SEM-235
```

### `docs/governance/requirement-scopes/` (30)

```text
1014.json 1016.json 1069.json 1072.json 1237.json 1352.json 1353.json 1354.json
1355.json 1365.json 1367.json 1368.json 1370.json 1649.json 1914.json 1958.json
2116.json 2118.json 219.json 298.json 299.json 307.json 309.json 954.json
972.json 973.json 974.json 975.json 976.json README.md
```

### `docs/decisions/adrs/` (76)

```text
README.md adr-009 adr-010 adr-014 adr-015 adr-016 adr-018 adr-019
adr-021 adr-023 adr-024 adr-025 adr-026 adr-027 adr-028 adr-029
adr-030 adr-031 adr-032 adr-033 adr-035 adr-036 adr-037 adr-038
adr-039 adr-040 adr-041 adr-042 adr-044 adr-045 adr-047 adr-052
adr-055 adr-056 adr-058 adr-059 adr-061 adr-062 adr-063 adr-068
adr-069 adr-070 adr-075 adr-076 adr-078 adr-079 adr-080 adr-081
adr-086 adr-093 adr-095 adr-096 adr-097 adr-103 adr-104 adr-105
adr-106 adr-107 adr-110 adr-111 adr-112 adr-113 adr-114 adr-116
adr-117 adr-118 adr-119 adr-120 adr-121 adr-122 adr-123 adr-124
adr-125 adr-126 adr-127 adr-index.yaml
```

### `contracts/` (40)

```text
README.md
concept-authority/behavioral-relations-v1.json
concept-authority/history/behavioral-relations-v1-rev10.json
concept-authority/history/behavioral-relations-v1-rev11.json
concept-authority/history/behavioral-relations-v1-rev12.json
concept-authority/history/behavioral-relations-v1-rev13.json
concept-authority/history/behavioral-relations-v1-rev8.json
concept-authority/history/behavioral-relations-v1-rev9.json
fixtures/concept-authority/behavioral-relations-v1/valid/reference.json
fixtures/experiment-core/adaptive-difficulty/README.md
fixtures/profiles/behavioral-relation-profile-v1/invalid/incomplete-crossing-domain.json
fixtures/profiles/behavioral-relation-profile-v1/invalid/multi-operation-truncated-heads.json
fixtures/profiles/behavioral-relation-profile-v1/invalid/multi-operation-wrong-projection.json
fixtures/profiles/behavioral-relation-profile-v1/invalid/overlapping-crossing-labels.json
fixtures/profiles/behavioral-relation-profile-v1/invalid/shared-crossing-authority.json
fixtures/profiles/behavioral-relation-profile-v1/valid/multi-operation-crossing.json
fixtures/profiles/behavioral-relation-profile-v1/valid/participant-crossing.json
fixtures/profiles/behavioral-relation-profile-v1/valid/participant-opacity-theorem.json
fixtures/profiles/participant-information-reconstruction-profile-v1/invalid/executable-dispatch.json
fixtures/profiles/scientific-completeness-assessment-v1/valid/minimal.json
fixtures/sdl/mixed-control-v1/README.md
fixtures/sdl/participant-inject-delivery-v1/README.md
fixtures/sdl/runtime-package-repository-v1/README.md
fixtures/sdl/sdl-yaml-v1/README.md
fixtures/sdl/semantic-vectors-v1/README.md
fixtures/sdl/variation-points-v1/README.md
profiles/behavioral-relation/participant-crossing-dpbb-finite-v1.json
profiles/behavioral-relation/participant-crossing-multi-operation-dpbb-finite-v1.json
profiles/behavioral-relation/participant-opacity-theorem-v1.json
profiles/scientific-completeness/delivery-assessment-2026-07-12.json
profiles/scientific-completeness/delivery-assessment-2026-10-31.json
profiles/scientific-completeness/scientific-scenario-completeness-rev1.json
provenance/sdl-lineage-ledger-v1.json
provenance/sdl-lineage-ledger-v2.json
schemas/README.md
schemas/control-plane/assigned-trial-v1.json
schemas/plans/admitted-trial-plan-v1.json
schemas/profiles/behavioral-relation-profile-v1.json
schemas/satisfiability/scenario-satisfiability-evidence-v1.json
schemas/satisfiability/scenario-satisfiability-evidence-v2.json
```

### `specs/` (68)

```text
README.md
agent-guidance/agent-guidance.yaml
authority/README.md
authority/authority-boundary.yaml
concept-authority/autonomous-behavior-vocabularies.md
concept-authority/concept-authority.md
concept-authority/controlled-vocabularies.md
conformance/contract-invariant-rules.md
conformance/contract-predicate-sources.json
conformance/contract-validation-regressions.md
evolution/README.md
evolution/deprecation-records.yaml
evolution/versioning-deprecation-and-migration.md
formal/README.md
formal/artifact-transformations/README.md
formal/assurance-fulfillment.yaml
formal/assurance-policy.yaml
formal/behavioral-relations/README.md
formal/composition-readiness.md
formal/experiment-core/README.md
formal/exploit-path-analysis/README.md
formal/objectives/README.md
formal/objectives/declarative-objective-semantics.md
formal/objectives/window-consistency.md
formal/observability-evidence-plane.md
formal/participant-behavior-model/README.md
formal/participant-episode-model/README.md
formal/participant-runtime/README.md
formal/participant-semantics/README.md
formal/participant-semantics/adversarial-flow-control.md
formal/participant-semantics/information-flow-control.md
formal/participant-semantics/participant-crossing-machine-check.md
formal/participant-semantics/participant-crossing-models.md
formal/participant-semantics/participant-crossing-multi-operation-models.md
formal/participant-semantics/participant-crossing-runtime-mapping.md
formal/participant-semantics/participant-opacity-proof-evidence.json
formal/participant-semantics/participant-predicate-opacity.md
formal/participant-semantics/reusable-mixed-control.md
formal/participant-semantics/runtime-mapping/capture-0e6b342e0d43a23d262829641881c33c4a9e525cc52dc5981152e62390245538/manifest.json
formal/participant-semantics/runtime-mapping/capture-4474b68b962df3bcab1a8c44dd2db2ae0883b17c9e3b1e592939be8d1e511754/manifest.json
formal/participant-semantics/runtime-mapping/capture-4b8b5edbc127debd9eddcc003aa2c8f9ed69ce3962feba2a9dcd53cd4669a7d1/manifest.json
formal/participant-semantics/semantic-coverage.md
formal/participant-semantics/semantic-coverage/behavior-model-and-runtime.md
formal/participant-semantics/semantic-coverage/design-commitments-sem-208-to-211.md
formal/participant-semantics/semantic-coverage/design-commitments-sem-212-to-215.md
formal/participant-semantics/semantic-coverage/family-rows.md
formal/participant-semantics/semantic-coverage/invariants-i1-to-i18.md
formal/planner/README.md
formal/planner/dependency-ordering.md
formal/realization/README.md
formal/realization/envelope-semantics.md
formal/realization/explicitness-and-realization.md
formal/runtime-contracts/README.md
formal/runtime-contracts/backend-operation-supervision.md
formal/runtime-contracts/evaluator-results.md
formal/runtime-contracts/participant-backend-contracts.md
formal/runtime-contracts/workflow-results.md
formal/runtime-control-plane/supervision.md
formal/scenario-satisfiability/README.md
formal/scenario-variation-trial-realization/README.md
formal/scenario-variation-trial-realization/cleanup-contracts.md
formal/sdl-phases/README.md
formal/time-model/README.md
formal/validation-admission-profiles/README.md
formal/workflows/README.md
formal/workflows/compensation.md
formal/workflows/goal-oriented-steps.md
formal/workflows/state-machine.md
```

### Other paths (35)

```text
.claude/agents/completion-verifier.md
.claude/hooks/check_policy_after_edit.sh
.claude/hooks/protect_files.sh
.claude/hooks/verify-extra.sh
.claude/rules/implementation-quality.md
.gc/fix_1829_sonar.py
.gc/plan-rules.md
.github/ISSUE_TEMPLATE/bug_report.md
.github/dependabot.yml
.github/workflows/bootstrap-qualification.yml
.github/workflows/canonical-verification.yml
.github/workflows/ci.yml
.github/workflows/codeql.yml
.github/workflows/docs.yml
.github/workflows/go-release.yml
.github/workflows/post-merge-closing-issue-audit.yml
.github/workflows/pr-body-policy.yml
.github/workflows/pr-title-lint.yml
.github/workflows/python-free-threaded-preview.yml
.github/workflows/release-classification.yml
.github/workflows/release-please.yml
.github/workflows/scorecard.yml
.ground-control.yaml
AGENTS.md
tools/policy/adr.py
tools/policy/adr_policy.yaml
tools/policy/class_ancestry.py
tools/policy/common.py
tools/policy/historical_identity_records.json
tools/policy/import_contracts.toml
tools/policy/oversized_allowlist.yaml
tools/policy/repo_policy.py
tools/policy/requirement_governance.py
tools/policy/requirement_order.yaml
tools/policy/source_index.py
```
