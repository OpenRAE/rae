---
id: SEM-230
title: "Participant Information-Flow And Control Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-07-15T05:45:06.805688Z
updated_at: 2026-09-20T00:00:00Z
---

# SEM-230 — Participant Information-Flow And Control Semantics

## Statement

The ecosystem shall define revisioned participant-relative information-flow and control semantics for input admission, output projection, disclosure and declassification, transformation, observable and hidden action labels, policy change over time, and the precise relation and assurance boundary of every noninterference or behavioral claim.

## Rationale

Existing participant action, observation, visibility, runtime, and behavioral-relation authorities are adjacent but do not define one coherent policy decision model or a governed noninterference claim surface.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1395` (Independently derived bounded multi-operation crossing semantics)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/multi_abstract.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-multi-operation-models.md` (Revisioned projection, policy/history separation and explicit assurance limits)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#971` (Independent single-operation formal model construction)

- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/model-construction.md` (Construction boundary and source derivation)


- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/abstract.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/concrete.go`

- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1013` (Compose the existing SEM-230 authority in SEM-234 without changing its runtime contract)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/cross-backend-participant-control.md` (Revisioned mixed-composition compatibility boundary)
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-flow-control-relation-v1.json` (SEM-230 portable participant flow-control relation schema)
- IMPLEMENTS → GITHUB_ISSUE `1002` (Issue #1002 portable flow-control contracts)
- DOCUMENTS → GITHUB_ISSUE `803` (Document participant I/O control authoring, operations, and claim boundaries)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/information-flow-control.md` (SEM-230 participant information-flow and control semantics)
- IMPLEMENTS → SPEC `contracts/concept-authority/behavioral-relations-v1.json` (Behavioral relation catalog rev2 policy-noninterference authority)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/behavioral_claims.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/behavioral_claims_prose.go`
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-085-participant-information-flow-and-control.md` (ADR-085 participant information-flow and control decision)
- IMPLEMENTS → DOCUMENTATION `docs/explain/sdl/lineage.md` (SDL formal lineage and prior-work mapping)
- IMPLEMENTS → CONFIG `contracts/provenance/sdl-lineage-ledger-v2.json` (Machine-readable SDL lineage ledger)
- IMPLEMENTS → CONFIG `specs/formal/assurance-fulfillment.yaml` (Formal assurance fulfillment mapping)
- IMPLEMENTS → DOCUMENTATION `docs/research/lineage/source-audit-2026-07-12.md` (Formal lineage source audit)
- TESTS → TEST `implementations/tooling/go/governance/behavioral_claims_reference_test.go`
- IMPLEMENTS → GITHUB_ISSUE `796` (SEM-230 — Participant Information-Flow And Control Semantics)
- IMPLEMENTS → GITHUB_ISSUE `802` (Migrate participant I/O control semantics and existing carriers)
- IMPLEMENTS → DOCUMENTATION `docs/migration/participant-information-flow-control.md` (Participant information-flow control migration guide)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-802-api-423-participant-control-migration-preflight.md` (Issue #802 participant-control migration architecture preflight)
- TESTS → TEST `implementations/go/cmd/researchobserve/behavioral_claims_test.go`
- DOCUMENTS → DOCUMENTATION `docs/public/participant-control.md` (Participant input and output control guide)

- IMPLEMENTS → GITHUB_ISSUE `1070` (Modular participant-control semantic publication)
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/modular-participant-control.md` (Reuses participant projection and exact-cut relation boundaries)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#973` (Observable labels, policy-cut replay and divergence distinctions)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/mutations.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-counterexamples.md` (Revisioned projection and assurance boundary)
- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/mutations_test.go`

- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-machine-check.md` (Finite relation boundary, security and data flows)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/composition_test.go` (Bounded composition with incumbent SEM-230 authority)
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/crossing_test.go` (SEM-230 bounded information-flow control tests)
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/control_test.go` (Incumbent projection for supervisor-only injects)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#974` (Machine-check finite participant-crossing bisimulation)
