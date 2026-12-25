---
id: SEM-234
title: "Mixed Cross-Backend Participant-Control Composition"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 4
created_at: 2026-07-31T02:14:06.833733Z
updated_at: 2026-09-24T01:59:47Z
---

# SEM-234 — Mixed Cross-Backend Participant-Control Composition

## Statement

RAES SHALL define a revisioned mixed cross-backend participant-control composition profile that: (1) supports both alternative realization of one authored scenario in simulation or emulation/operation and simultaneous composed realization across two or more admitted apparatus components; (2) allocates stable compiled participant, controlled-scope, action-family, observation-source, and crossing refs without adding backend choice to portable SDL meaning; (3) binds every composition edge to apparatus identities, authority, mapping, participant/audience policy, temporal coupling and governed order, mapping loss, failure behavior, and evidence; (4) keeps participant identity, acting controller, action admission, backend realization responsibility, HLA-style ownership, routing, and disclosure authority distinct; (5) represents linked inter-trial realization changes and only finite pre-admitted within-run membership/phase schedules without rewriting trial identity or history; (6) distinguishes open/closed control-loop posture, world assumption, and federation membership; (7) rejects or explicitly weakens compositions with missing, stale, unsupported, contradictory, or unmapped authority, capability, policy, clock/order, or evidence; and (8) requires an admitted mixed edge or staged handoff to execute its subject mapping, bridge or transfer, time coordination, and readback under the owning operation, with distinct correlated execution, delivery, observation, partial/unknown, and handoff facts.

## Rationale

Existing RAES authorities support backend-neutral participant semantics, one selected realization envelope, a single acting controller, crossings, time, capability, and evidence, but do not define simultaneous mixed simulation/emulation composition or staged cross-runtime realization. HLA, co-simulation, cyber-range, LVC, and digital-twin precedents show that routing, ownership, time, topology, and empirical transfer need separate, evidenced treatment.

Executable realization must discharge the admitted edge and time obligations. A reference, timestamp, or backend success value cannot itself prove delivery, participant observation, or a native responsibility handoff.

## Traceability



- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1016` (Coordinate mixed participant runtimes fail-closed)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/mixed_phases.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/recovery.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- IMPLEMENTS → SPEC `contracts/schemas/snapshots/runtime-snapshot-v1.json` (Published mixed-runtime snapshot facts)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1016-mixed-runtime-coordination-preflight.md` (Issue #1016 architecture and authority boundary)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1014` (Publish portable mixed-composition contracts)
- IMPLEMENTS → SPEC `contracts/schemas/plans/mixed-participant-composition-profile-v1.json` (Closed portable composition profile schema)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/mixed_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/base/ingress/ingress.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- TESTS → TEST `implementations/go/contract/admission/mixed_local_test.go`
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1013` (Publish sem-234/rev1 semantic definition; no runtime realization claim)
- IMPLEMENTS → SPEC `specs/formal/participant-semantics/cross-backend-participant-control.md` (Revisioned composition, admission and phase semantics)
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/mixed-participant-composition.md` (Worked cases, clause matrix and bounded assurance)
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- TESTS → TEST `implementations/tooling/go/governance/tooling_cases_test.go`
- TESTS → TEST `implementations/tooling/go/bootstrap/bootstrap_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1013-sem-234-mixed-participant-control-preflight.md` (Composition authority and current-carrier compatibility)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1015` (Admit mixed and staged participant trial realizations)
- IMPLEMENTS → SPEC `contracts/schemas/plans/admitted-trial-plan-v1.json` (Mixed-composition binding, profile refs, and source lineage)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_plan.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/compiler.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/inputs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/types.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_source.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_fragment.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_provenance.go`
- VERIFIES → SPEC `contracts/fixtures/plans/trial-compiler-mixed-composition-v1/identity-vectors.json` (Mixed compiler identity conformance vectors)
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/composition_model_test.go` (Finite trusted-context composition oracle, not production enforcement)
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/composition_test.go` (Admission, projection, phase and progressive-specification witnesses)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/researchcapture/inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_history.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_archive.go`
- VERIFIES → SPEC `docs/research/formal-semantic-validation/bundles/retest-v36.json` (Issue #1016 source-bound formal replay release)
- VERIFIES → SPEC `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1016-v36.json` (Issue #1016 source-bound specification-coverage release)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1016` (Coordinate mixed participant runtimes fail-closed)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1017` (Conform mixed-composition backend capabilities)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1018` (Demonstrate mixed cross-backend participant control)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1019` (Reconcile mixed participant-control claims)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-102-mixed-cross-backend-participant-control.md` (ADR-102: Mixed Cross-Backend Participant Control)
- DOCUMENTS → DOCUMENTATION `docs/research/cross-backend-participant-control/composition-architecture.md` (Mixed cross-backend participant-control composition architecture)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#813` (Design cross-backend participant control against simulation and cyber-range precedents)
- IMPLEMENTS → GITHUB_ISSUE `1355` (Executable mixed mapping, time, stage evidence, and handoff)
