---
id: API-409
title: "Participant External Input And Intervention Contracts"
status: ACTIVE
type: INTERFACE
priority: SHOULD
wave: 3
created_at: 2026-04-03T06:16:04.587331Z
updated_at: 2026-10-23T00:00:00Z
---

# API-409 — Participant External Input And Intervention Contracts

## Statement

The ecosystem shall define portable plain-data contracts for external action proposals, approvals or denials, directions, interventions, handoffs, overrides, and cancellations where mixed-control participant modes are supported, preserving controller and authority identity, order, policy revision, provenance, evidence, and explicit disposition.

Occurrence contracts shall bind a pinned reusable permission to exact
participant/episode, source-controller authority, state and target revisions,
admitted order, evaluated validity and occurrence-specific evidence. Proposal
identities shall not be policy-edge identities. Targets shall be available and
eligible at the evaluated cut: direction permits declared proposal/action/control
targets and intervention permits action/control/attempt targets. Rejected
attempts shall distinguish attempted coordinates from observed state and shall
neither assert valid application nor authorize state advancement. Historical
reference, authorizing eligibility and accepted-state advancement shall remain
separate, including conflicting decisions and immutable replay meaning.

## Rationale

Issue #794 found that mixed-control input needs more than an undifferentiated external-input envelope: approval, direction, intervention, handoff, override, cancellation, admission, and execution are separate facts.

Issue #1351 separates reusable declarations from exact occurrence context and
reconciles target sets, rejected attempts and historical-reader semantics.

## Semantic amendment and evidence boundary

[ADR-110](../../decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md)
and [MC-01–MC-09](../../../specs/formal/participant-semantics/reusable-mixed-control.md)
define the #1351 amendment. ACTIVE records the accepted contract, not proof
that every amended clause is implemented. Existing code/schema links evidence
the legacy fixed-coordinate form; the new bounded tests evidence a design
projection. Executable adoption and historical readers must meet the
[migration contract](../../migration/reusable-mixed-control.md).

Issue #1363 publishes `participant-control-occurrence-v2` and its contextual
joins in the owning validator. The installed #1364 reusable-control path produces v2 occurrences; #1368 joins
those exact accepted events to independently governed delivery. Planning without
explicit matching installed-owner admission retains its refusal.

## Traceability

- IMPLEMENTS → SPEC `specs/formal/participant-semantics/reusable-mixed-control.md` (Exact occurrence/target/rejection semantic amendment; not runtime conformance)
- IMPLEMENTS → GITHUB_ISSUE `1351` (Semantic decision and canonical requirement amendment)
- DOCUMENTS → DOCUMENTATION `docs/decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md` (Accepted-on-merge policy/occurrence decision)
- DOCUMENTS → DOCUMENTATION `docs/migration/reusable-mixed-control.md` (Producer/reader and historical-meaning rules)
- DOCUMENTS → DOCUMENTATION `docs/research/reusable-mixed-control/cases.md` (Worked cycles and bounded evidence claims)

- IMPLEMENTS → GITHUB_ISSUE `1072` (Typed modular requests referencing incumbent control authorities)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_occurrence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_models.go`
- TESTS → TEST `implementations/go/contract/admission/control_models_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1072-api-409-control-effect-bindings-preflight.md` (Reuse of incumbent control/effect authority)

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/facts.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/flow_bindings.go`
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1002` (Issue #1002 portable flow-control contracts)
- DOCUMENTS → GITHUB_ISSUE `794` (Assess and design formal participant I/O control with information-flow and bisimulation semantics)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Issue #794 participant information-flow/control requirement disposition)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/contractgen/main.go`
- IMPLEMENTS → CONFIG `contracts/schema-publication/entries/participant-control-occurrence-v1.json` (API-409 schema publication entry)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-control-occurrence-v1.json` (API-409 participant control occurrence v1 schema)
- TESTS → TEST `implementations/go/contract/admission/control_fold_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/occurrence_test.go` (Bounded abstract-model falsification; not production realization)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-252-api-409-participant-intervention-contracts-preflight.md` (API-409 architecture preflight)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/lineage.md` (API-409 participant-control lineage and nonclaims)

- IMPLEMENTS → GITHUB_ISSUE `1363` (API-409 v2 occurrence carrier and contextual joins; executable adoption not claimed)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_mixed.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_fold_targets.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_occurrence_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_fold.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CONFIG `contracts/schema-publication/entries/participant-control-occurrence-v2.json` (API-409 v2 schema publication entry)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-control-occurrence-v2.json` (API-409 participant control occurrence v2 schema)

- IMPLEMENTS → GITHUB_ISSUE `1368` (Exact accepted-control application in installed participant inject delivery)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_inject.go`
- DOCUMENTS → DOCUMENTATION `docs/public/guides/external-injects.md` (Installed control/delivery context and evidence limits)
