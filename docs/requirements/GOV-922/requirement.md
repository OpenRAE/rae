---
id: GOV-922
title: "Controlled Vocabularies And Enumerations"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-05T15:37:12.514093Z
updated_at: 2026-09-18T00:00:00Z
---

# GOV-922 — Controlled Vocabularies And Enumerations

## Statement

The ecosystem shall define controlled vocabularies and enumerations for portable declared concepts where stable cross-artifact comparison is required, while permitting governed extension space for concepts that are RAES-native, experimental, or still evolving.

## Rationale

A mature interoperability surface needs stable portable terms where comparison matters, but it also needs governed extension space so evolving concepts do not force premature standardization or uncontrolled drift.

## Traceability

- DOCUMENTS → SPEC `specs/concept-authority/concept-authority.md` (Concept authority specification)
- TESTS → TEST `implementations/go/contract/concept/concept_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
- DOCUMENTS → SPEC `specs/concept-authority/controlled-vocabularies.md` (Controlled vocabularies and enumerations spec)
- DOCUMENTS → SPEC `contracts/concept-authority/controlled-vocabularies-v1.json` (Authoritative controlled vocabulary catalog)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-concept-model.md` (Shared concept model design note)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/contractgen/main.go`
- DOCUMENTS → DOCUMENTATION `contracts/schemas/README.md` (Schema publication README)
- DOCUMENTS → DOCUMENTATION `CHANGELOG.md` (Project changelog)
- IMPLEMENTS → SCHEMA `contracts/schemas/artifact-requirements/artifact-requirement-v1.json` (Published vocabulary validation)
- IMPLEMENTS → SCHEMA `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (Published vocabulary validation)
- IMPLEMENTS → SCHEMA `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (Published vocabulary validation)
- IMPLEMENTS → SCHEMA `contracts/schemas/sdl/instantiated-scenario-v1.json` (Published vocabulary validation)
- IMPLEMENTS → SCHEMA `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Published vocabulary validation)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/issue-1206-runtime-vocabulary-preflight.md` (Runtime vocabulary scope and semantics)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (Runtime vocabulary scope and semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/language-extensibility/scope-inventory.md` (Runtime vocabulary scope and semantics)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/model_validators.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_images.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/sdlrules/runtime_inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_process_limits.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/planned_requirements.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/concerns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_database.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_datastore.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_dns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_forwarding.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_listeners.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_mounts.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_runtime_fields.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_network_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_commands.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/projection_runtime.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_software.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile_recursive.go`
- TESTS → TEST `implementations/go/processor/realization/projection_reference_test.go`
- TESTS → TEST `implementations/go/sdl/private_protocol_test.go`
- IMPLEMENTS → SPEC `specs/sdl/runtime-inventory.md` (Runtime identity extension and ownership contract)
- IMPLEMENTS → GITHUB_ISSUE `1206` (Governed runtime vocabulary identities)
- TESTS → TEST `implementations/go/processor/realization/relations_reference_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v8.json` (Replayed evidence for the current vocabulary implementation)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/execution-snapshot-v8.json` (Replayed evidence for the current vocabulary implementation)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/analysis-v7.json` (Replayed evidence for the current vocabulary implementation)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1204-v7.json` (Replayed evidence for the current vocabulary implementation)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/execution-snapshot-v7.json` (Replayed evidence for the current vocabulary implementation)
- TESTS → TEST `implementations/go/processor/planning/prepared_runtime_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_selection_test.go`
- TESTS → TEST `implementations/go/processor/realization/coverage_processor_plan_test.go`
- TESTS → TEST `implementations/go/processor/realization/os_evidence_binding_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`
- TESTS → TEST `implementations/go/internal/contract/sdlrules/runtime_inventory_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capability_domains.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/concern.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/satisfiability_translation.go`
- IMPLEMENTS → GITHUB_ISSUE `959` (Audit controlled identity vocabularies and their surrounding runtime contracts)
- DOCUMENTS → DOCUMENTATION `docs/research/language-extensibility/product-semantics-audit.md` (Current family dispositions, evidence, migration ownership and prevention)
- DOCUMENTS → DOCUMENTATION `docs/research/language-extensibility/product-semantics-fields.md` (Field-level semantic ownership across runtime families)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/issue-959-product-shaped-semantics-preflight.md` (Audit architecture boundaries)
- IMPLEMENTS → GITHUB_ISSUE `1298` (Extensible HTTP wire-method identity)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/issue-1298-http-method-identity-preflight.md` (HTTP method identity architecture boundary)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-026-application-http-surface-inventory.md` (Application HTTP surface identity decision)
- IMPLEMENTS → SCHEMA `contracts/schemas/sdl/materialized-scenario-v1.json` (Published HTTP method identity validation)
- TESTS → TEST `implementations/go/sdl/snapshot_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1211` (Integrated progressive specification conformance and recurrence prevention)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/issue-1211-progressive-conformance-preflight.md` (Integrated conformance architecture boundary)
- TESTS → TEST `implementations/go/contract/admission/realization_observation_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/language-extensibility/progressive-conformance-evidence.md` (Integrated acceptance and external journey evidence map)
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/execution-snapshot-v20.json` (Fresh evidence for corrected runtime guidance without changing coverage claims)
