---
id: API-423
title: "Participant Crossing Policy And Evidence Contracts"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-07-15T05:45:06.923147Z
updated_at: 2026-07-26T14:27:17.956295Z
---

# API-423 — Participant Crossing Policy And Evidence Contracts

## Statement

The ecosystem shall define portable plain-data contracts for participant ingress and egress policy decisions, transformations, disclosures, interventions, participant-directed inject deliveries, and their bounded evidence and provenance without imposing a generic message transport or duplicating existing participant carriers.

## Rationale

API-406 and API-409 provide adjacent carriers, but no common contract records the policy revision, decision basis, transformation, marking, loss, weakening, and evidence for a governed participant-boundary crossing.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1395` (Bounded independent formal representation of crossing contracts)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/multi_concrete.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/concrete.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-multi-operation-models.md` (Portable crossing and cached-result boundary without a new message carrier)
- TESTS → TEST `implementations/go/processor/analysis/opacity_profile_test.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#971` (Independent single-operation formal model construction)

- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/model-construction.md` (Construction boundary and source derivation)


- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/aut.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1016` (Bind mixed-runtime dispatch to exact participant crossing facts)
- IMPLEMENTS → GITHUB_ISSUE `1072` (Modular crossing, inject and evidence bindings)
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- TESTS → TEST `implementations/go/contract/admission/control_models_test.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1014` (Bind composition edges to participant crossing policy and evidence authority)
- IMPLEMENTS → SPEC `contracts/schemas/plans/mixed-participant-composition-profile-v1.json` (Typed crossing subject, policy, loss, and evidence bindings)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/mixed_local.go`
- TESTS → TEST `implementations/go/contract/admission/mixed_local_test.go`
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1013` (Compose the existing API-423 authority in SEM-234 without changing its runtime contract)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/cross-backend-participant-control.md` (Revisioned mixed-composition compatibility boundary)
- IMPLEMENTS → GITHUB_ISSUE `1002` (Issue #1002 portable flow-control contracts)
- IMPLEMENTS → GITHUB_ISSUE `1003` (Issue #1003 enforce participant flow policy at final runtime sinks)
- DOCUMENTS → GITHUB_ISSUE `803` (Document participant I/O control authoring, operations, and claim boundaries)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/crossing_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_local.go`
- IMPLEMENTS → GITHUB_ISSUE `798` (API-423 participant crossing policy and evidence contracts)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-crossing-occurrence-v1.json` (Published participant crossing occurrence schema)
- IMPLEMENTS → ADR `docs/decisions/issue-798-api-423-participant-crossing-contracts-preflight.md` (API-423 architecture preflight)
- IMPLEMENTS → GITHUB_ISSUE `802` (Migrate participant I/O control semantics and existing carriers)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-802-api-423-participant-control-migration-preflight.md` (Issue #802 participant-control migration architecture preflight)
- IMPLEMENTS → DOCUMENTATION `docs/migration/participant-information-flow-control.md` (Participant information-flow control migration guide)
- TESTS → TEST `implementations/go/cmd/researchobserve/behavioral_claims_test.go`
- DOCUMENTS → DOCUMENTATION `docs/public/participant-control.md` (Participant input and output control guide)
- IMPLEMENTS → SPEC `contracts/schemas/profiles/participant-boundary-flow-policy-v1.json` (participant-boundary-flow-policy-v1 published schema)

- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-machine-check.md` (Finite relation boundary, security and data flows)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/composition_test.go` (Bounded composition with incumbent API-423 authority)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#974` (Machine-check finite participant-crossing bisimulation)

- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-crossing-evidence-v1.json` (Runtime-owned participant delivery tool composition, issue #1829)
