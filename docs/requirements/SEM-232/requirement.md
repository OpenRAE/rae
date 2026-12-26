---
id: SEM-232
title: "Proof-Bearing Participant-Crossing Bisimulation"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 4
created_at: 2026-07-29T16:10:45.780882Z
updated_at: 2026-07-29T16:10:45.780882Z
---

# SEM-232 — Proof-Bearing Participant-Crossing Bisimulation

## Statement

The RAES ecosystem SHALL define a revision-pinned participant/audience projection and independently derived abstract SEM-230 participant-crossing and concrete API-423/RUN-319 crossing-kernel labelled transition systems; for each governed profile that claims equivalence, it SHALL establish divergence-preserving branching bisimulation (the governed `divergence-preserving-branching-bisimulation` relation) between the declared initial states over the complete quantified carrier after hiding only the profile-declared finite mediation labels, and SHALL publish independently reproducible machine-check evidence binding the exact model, projection, mapping, source, tool, domain, witness or safe counterexample, and artifact digests. Formal equivalence, live-runtime realization, backend conformance, policy noninterference, and predicate opacity SHALL remain separate assurance claims, and no result SHALL be generalized beyond the named profile, carrier, order, time, probability, concurrency, controller, policy-cut, or backend boundary.

## Rationale

SEM-230 defines participant information-flow labels and projection, API-423 and RUN-319 define crossing contracts and mediation, and ASR-535 defines assurance discipline, but no existing requirement owns an exact bisimulation target, its independently constructed model pair, or a machine-checkable and independently reproduced result.

## Traceability

- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/mapping.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/export.go`
- DOCUMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-runtime-mapping.md` (State/transition mapping, data flows, security boundary and reproduction)
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/mapping_test.go`
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`

- DOCUMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-multi-operation-models.md` (Separate finite profile, projection and failure boundary)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/multi-operation-construction.md` (Independent construction and historical-source preservation)
- TESTS → TEST `implementations/go/processor/analysis/opacity_profile_test.go`

- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1395` (Model multiple operations and interleaved retries)



- DOCUMENTS → CODE_FILE `implementations/go/contract/admission/behavioral_profile.go`

- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/model-construction.md` (Construction boundary and source derivation)



- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#971` (Implement independent participant-crossing proof models)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#972` (Map the reference runtime to the participant-crossing proof model)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#973` (Build the participant-crossing bisimulation counterexample corpus)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#974` (Machine-check finite participant-crossing bisimulation)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#975` (Independently reproduce participant-crossing bisimulation)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#976` (Publish reproduced participant-crossing bisimulation documentation)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#811` (Design a proof-bearing participant-control bisimulation result)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-100-participant-crossing-bisimulation.md` (ADR-100: Proof-Bearing Participant-Crossing Bisimulation)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-bisimulation.md` (Participant-Crossing Bisimulation)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/implementation-program.md` (Participant-Crossing Bisimulation Implementation Program)
- DOCUMENTS → CONFIG `contracts/concept-authority/behavioral-relations-v1.json` (Behavioral relation catalog revision rev6)

- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/mutations.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/formula.go`
- DOCUMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-counterexamples.md` (Exact carrier, relation and trust boundaries)
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/machine_test.go`
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/mutations_test.go`
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/witness_test.go`

- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- DOCUMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-machine-check.md` (Finite relation boundary, security and data flows)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_selection.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_bind.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/mcrl2.go`
- DOCUMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/sandbox.go`
- TESTS → TEST `implementations/tooling/go/internal/verification/remaining_test.go`


- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/export.go`
- IMPLEMENTS → CONFIG `contracts/concept-authority/behavioral-relations-v1.json` (Catalog rev14 records the finite model-check axis only)
- IMPLEMENTS → DOCUMENTATION `docs/public/participant-control.md` (Reader-facing finite result, claim binding, publication facts, and nonclaims)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-976-crossing-evidence-identity-design.md` (Subject identity, execution provenance, admission, and publication)
- IMPLEMENTS → CODE_FILE `implementations/go/cmd/researchobserve/behavioral_claims.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/completeness.go`
- IMPLEMENTS → SPEC `contracts/profiles/scientific-completeness/delivery-assessment-2026-10-31.json` (Behavioral-relation evidence for the reproduced finite result without profile promotion)
- TESTS → TEST `implementations/tooling/go/governance/behavioral_claims_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/scientific_completeness_reference_test.go`
- TESTS → TEST `implementations/go/contract/profile/claims_test.go`
- TESTS → TEST `implementations/go/contract/admission/behavioral_test.go`
- TESTS → TEST `implementations/go/cmd/researchobserve/behavioral_claims_test.go`
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/proof_test.go`
- TESTS → TEST `implementations/go/contract/admission/crossing_opacity_boundary_test.go`
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-100-participant-crossing-bisimulation.md` (ADR-100 amendment records the completed #971-#976 work and the ACTIVE transition)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/mapping.go`
