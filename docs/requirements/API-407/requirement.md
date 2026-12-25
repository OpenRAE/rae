---
id: API-407
title: "Participant Feature Support And Constraint Declaration"
status: ACTIVE
type: INTERFACE
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:16:04.357369Z
updated_at: 2026-09-24T01:59:47Z
---

# API-407 — Participant Feature Support And Constraint Declaration

## Statement

Backend manifests shall declare unsupported, constrained, or partially supported participant features without ambiguity, distinct from general realization-support and disclosure declarations that apply across concern domains. For admitted mixed participant control, effective provider-local support and installed mapping, bridge, time-coordination, and readback services shall be checked in context; declaration or method presence alone does not establish executable support. Authorized weaker support shall retain its constraint, loss, disclosure, and evidence limits.

## Rationale

Requirement inventory expansion. Participant-feature boundaries need to be explicit in their own right, while broader realization-handling rules are covered separately.

## Traceability


- TESTS → TEST `implementations/go/contract/admission/temporal_source_test.go`

- IMPLEMENTS → GITHUB_ISSUE `1072` (Modular provider declaration and effective support bindings)
- TESTS → TEST `implementations/go/processor/manifest_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1072-api-407-feature-support-preflight.md` (Declaration, installation and effective-support guardrails)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1014` (Resolve mixed-composition feature strength per provider)
- IMPLEMENTS → SPEC `contracts/schemas/plans/mixed-participant-composition-profile-v1.json` (Closed per-allocation feature requirement and downgrade authority carrier)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/mixed_local.go`
- TESTS → TEST `implementations/go/contract/admission/mixed_local_test.go`
- IMPLEMENTS → GITHUB_ISSUE `965` (Declare and validate backend participant-opacity realization)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-060-participant-backend-facing-contract-surface.md` (ADR-060 participant backend-facing contract surface)
- DOCUMENTS → SPEC `specs/formal/runtime-contracts/participant-backend-contracts.md` (Participant backend-facing contracts formal design (API-407 feature support))
- DOCUMENTS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json` (Generated backend manifest v2 schema with API-407 feature_support)
- DOCUMENTS → CONFIG `contracts/concept-authority/controlled-vocabularies-v1.json` (API-407 governed feature-support-level vocabulary)
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/contract/concept/concept_test.go`
- IMPLEMENTS → GITHUB_ISSUE `201` (Participant Feature Support And Constraint Declaration (API-407))
- IMPLEMENTS → GITHUB_ISSUE `1003` (Issue #1003 enforce participant flow policy at final runtime sinks)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_tool_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_support_autonomous.go`
- TESTS → TEST `implementations/go/contract/profile/profile_test.go`
- TESTS → TEST `implementations/go/backend/profile_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- IMPLEMENTS → GITHUB_ISSUE `801` (Declare participant I/O policy capability and realization support (API-407))
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#965` (Declare and validate backend participant-opacity realization)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1015` (Enforce provider-local feature support during mixed trial admission)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_source.go`
- IMPLEMENTS → GITHUB_ISSUE `1355` (Provider-local executable mixed-edge and timing support)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/mixed-backend-execution-binding-v1.json` (mixed-backend-execution-binding-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/mixed-backend-stage-report-v1.json` (mixed-backend-stage-report-v1 published schema)
