---
id: RUN-319
title: "Participant Information-Flow Policy Enforcement"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-07-15T05:45:06.979194Z
updated_at: 2026-07-28T03:49:46.735438Z
---

# RUN-319 — Participant Information-Flow Policy Enforcement

## Statement

The runtime shall enforce and record participant-relative crossing policies for input admission, output projection, intervention and handoff, participant-directed inject delivery, and governed transformations, failing closed when required semantics or backend capabilities are unavailable and preserving append-only decision and realization evidence.

## Rationale

Current admission, retrieval, lifecycle, and persistence surfaces do not yet form a complete portable enforcement path across participant ingress and egress.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1395` (Independent bounded formal representation; runtime enforcement remains unchanged)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/multi_concrete.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/concrete.go`
- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/multi-operation-construction.md` (Runtime correspondence exclusions and source-drift invalidation)

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#971` (Independent single-operation formal model construction)

- DOCUMENTS → DOCUMENTATION `docs/research/participant-bisimulation/model-construction.md` (Construction boundary and source derivation)


- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/aut.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1016` (Coordinate mixed participant runtimes behind the incumbent crossing decision)
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1003-sem-233-final-runtime-sinks-preflight.md` (Issue #1003 RUN-319 final-sink enforcement architecture preflight)
- IMPLEMENTS → GITHUB_ISSUE `1003` (Issue #1003 enforce participant flow policy at final runtime sinks)
- DOCUMENTS → GITHUB_ISSUE `803` (Document participant I/O control authoring, operations, and claim boundaries)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → GITHUB_ISSUE `799` (RUN-319 — Participant Information-Flow Policy Enforcement)
- IMPLEMENTS → DOCUMENTATION `docs/migration/participant-information-flow-control.md` (Participant information-flow control migration guide)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-802-api-423-participant-control-migration-preflight.md` (Issue #802 participant-control migration architecture preflight)
- IMPLEMENTS → GITHUB_ISSUE `802` (Migrate participant I/O control semantics and existing carriers)
- DOCUMENTS → DOCUMENTATION `docs/public/participant-control.md` (Participant input and output control guide)
- TESTS → TEST `implementations/go/cmd/researchobserve/behavioral_claims_test.go`
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#964` (Enforce declared participant-opacity profiles in the reference runtime)
- TESTS → TEST `implementations/go/contract/admission/crossing_opacity_boundary_test.go`
- IMPLEMENTS → GITHUB_ISSUE `964` (Enforce declared participant-opacity profiles in the reference runtime)
- IMPLEMENTS → GITHUB_ISSUE `1069` (Modular participant control composed inside the incumbent crossing boundary)

- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/machine.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/crossingcheck/result.go`
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-crossing-machine-check.md` (Finite relation boundary, security and data flows)
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#974` (Machine-check finite participant-crossing bisimulation)
