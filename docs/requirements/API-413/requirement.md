---
id: API-413
title: "Realization Support And Disclosure Declarations"
status: ACTIVE
type: INTERFACE
priority: MUST
wave: 2
created_at: 2026-04-05T00:54:58.521004Z
updated_at: 2026-08-11T00:00:00Z
---

# API-413 — Realization Support And Disclosure Declarations

## Statement

Processor and backend manifest surfaces shall declare the concern domains in which they can supply realizations for underspecified inputs, the kinds of constraints or exact requirements they can honor, and the realization disclosures they produce.

## Rationale

Current state: implemented. Processor and backend v2 manifest surfaces publish realization_support declarations over the shared authority stack. Backend manifests are now v2-only, and backend conformance fails when declared contract support does not cover the contracts required by the inferred runtime capability profile. Evaluator proposition declarations are binding at planner admission: compiled predicate, quantifier, evidence-channel, and v1 time-domain requirements must fit the target manifest.

## Traceability

- DOCUMENTS → DOCUMENTATION `contracts/schemas/README.md` (Published Contract Schemas Overview)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture)
- CONSTRAINS → ADR `ADR-008` (Processor Layer And Execution Artifact Boundaries)
- CONSTRAINS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json` (Backend Manifest Schema v2)
- CONSTRAINS → SPEC `contracts/schemas/processor-manifest/processor-manifest-v2.json` (Processor Manifest Schema v2)
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/go/contract/concept/concept_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/evaluation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1036-evaluator-capability-admission-remediation.md` (Issue 1036 remediation decision)
- IMPLEMENTS → GITHUB_ISSUE `1036` (Fine-grained evaluator capability admission)
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
