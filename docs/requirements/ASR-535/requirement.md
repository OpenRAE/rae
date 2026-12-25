---
id: ASR-535
title: "Participant Information-Flow And Relation Assurance"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-07-15T05:45:07.036951Z
updated_at: 2026-07-28T17:25:13.606038Z
---

# ASR-535 — Participant Information-Flow And Relation Assurance

## Statement

The ecosystem shall provide executable assurance for participant information-flow and control claims, including negative leakage and declassification cases, relation-bound claim records, bounded model checks or proofs where explicitly claimed, backend conformance evidence, and explicit nonclaims that prevent finite evidence from being promoted to universal noninterference or bisimulation.

## Rationale

ADR-081 governs relation discipline and current tests provide bounded evidence, but participant information-flow policy needs its own falsification, assurance-progression, and backend-conformance obligations.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `965` (Declare and validate backend participant-opacity realization)
- DOCUMENTS → GITHUB_ISSUE `800` (ASR-535 — Participant Information-Flow And Relation Assurance)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/text.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/backend-conformance.md` (ASR-535 participant-policy probe seam, coverage rule, and nonclaims)
- IMPLEMENTS → GITHUB_ISSUE `800` (ASR-535 — Participant Information-Flow And Relation Assurance)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/lineage.md` (ASR-535 adopted lineage, delivery status, evidence, and explicit nonclaims)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#961` (Implement bounded participant-opacity profiles and falsification)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#962` (Model-check finite participant-opacity profiles)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#965` (Declare and validate backend participant-opacity realization)
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- TESTS → TEST `implementations/go/processor/analysis/opacity_profile_test.go`
- IMPLEMENTS → GITHUB_ISSUE `961` (Implement bounded participant-opacity profiles and falsification)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/opacity_model.go`
- IMPLEMENTS → SPEC `contracts/schemas/formal-analysis/participant-opacity-model-check-evidence-v1.json` (Participant-opacity model-check evidence contract)
- TESTS → TEST `implementations/go/cmd/researchobserve/behavioral_claims_test.go`
- IMPLEMENTS → GITHUB_ISSUE `962` (Issue #962 finite participant-opacity model checking)
- IMPLEMENTS → GITHUB_ISSUE `963` (Prove participant-opacity relation theorems under declared assumptions)
- IMPLEMENTS → PROOF `specs/formal/participant-semantics/isabelle/Participant_Opacity.thy` (Kernel-checked participant-opacity theorem)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/proof_test.go`
- VERIFIES → PROOF `specs/formal/participant-semantics/participant-opacity-proof-evidence.json` (Participant-opacity proof evidence record)
- IMPLEMENTS → GITHUB_ISSUE `1109` (Make the offline Isabelle sandbox portable on Ubuntu)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1109-asr-535-isabelle-sandbox-portability.md` (Pinned proof-runtime allowlist decision)
- IMPLEMENTS → SPEC `contracts/schemas/formal-analysis/participant-opacity-analysis-evidence-v1.json` (participant-opacity-analysis-evidence-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/formal-analysis/participant-opacity-analysis-input-v1.json` (participant-opacity-analysis-input-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/formal-analysis/participant-opacity-model-check-input-v1.json` (participant-opacity-model-check-input-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/profiles/behavioral-relation-profile-v1.json` (behavioral-relation-profile-v1 published schema)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#973` (Bounded negative relation evidence with explicit nonclaims)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/formula.go`
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/machine_test.go`
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/witness_test.go`

- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-machine-check.md` (Finite relation boundary, security and data flows)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#974` (Machine-check finite participant-crossing bisimulation)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/toolchain.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/claims.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#975` (Fresh bounded measurement and separate review authority)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#976` (Reproduced finite model-check publication with explicit nonclaims)
- IMPLEMENTS → DOCUMENTATION `specs/formal/assurance-fulfillment.yaml` (FM3 participant-semantics fulfillment with the finite model-check artifacts)
- IMPLEMENTS → SPEC `contracts/profiles/scientific-completeness/delivery-assessment-2026-10-31.json` (Assessment evidence without profile promotion)
