---
id: ASR-519
title: "Realization Honesty And Disclosure Conformance"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-04-05T00:55:45.357920Z
updated_at: 2026-10-21T00:00:00Z
---

# ASR-519 — Realization Honesty And Disclosure Conformance

## Statement

The ecosystem shall provide validation and conformance artifacts that detect silent relaxation of binding declarations and missing disclosure of processor or backend realizations for underspecified concerns.

## Rationale

Current state: identified gap. Honest portability needs executable checks against silent approximation and undisclosed gap-filling, not just documentation.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `1237` (Exact observation-source conformance repair)
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/realization/realization.go`

- DOCUMENTS → GITHUB_ISSUE `490` (Issue #490 contributes the first ASR-519 conformance artifact (planner realization-support gate))
- TESTS → TEST `implementations/go/processor/realization/os_evidence_binding_test.go`
- IMPLEMENTS → GITHUB_ISSUE `491` (SEM-218 realization enforcement 3/3 (issue #491))
- DOCUMENTS → GITHUB_ISSUE `715` (03: Add guest-observed libvirt realization probes (ASR-519))
- DOCUMENTS → GITHUB_ISSUE `717` (05: Certify the libvirt reference scenario with honest evidence (ASR-519))
- IMPLEMENTS → GITHUB_ISSUE `100` (01: Publish configuration-specific libvirt realization envelopes (ASR-519))
- IMPLEMENTS → SPEC `contracts/schemas/realization-envelope/realization-envelope-v1.json` (Published realization-envelope-v1 schema)
- IMPLEMENTS → CONFIG `contracts/realization-envelopes/libvirt-qemu/generic-v1.json` (Generic libvirt realization envelope)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-070-realization-envelope-semantics.md` (ADR-070 realization-envelope semantics)
- IMPLEMENTS → CONFIG `contracts/realization-envelopes/libvirt-qemu/techvault-appliance-v1.json` (TechVault appliance realization envelope)
- IMPLEMENTS → SPEC `specs/formal/realization/envelope-semantics.md` (Formal realization-envelope semantics)
- IMPLEMENTS → SPEC `specs/authority/authority-boundary.yaml` (Realization-envelope normative authority registration)
- TESTS → TEST `implementations/go/processor/planning/prepared_selection_test.go`
- TESTS → TEST `implementations/go/processor/realization/observation_support_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- TESTS → TEST `implementations/tooling/go/governance/authority_boundary_test.go`
- IMPLEMENTS → CODE_FILE `examples/scenarios/techvault-bounded-native.sdl.yaml` (ASR-519 implementation artifact)
- IMPLEMENTS → GITHUB_ISSUE `714` (02: Enforce honest TechVault appliance realization disclosure (ASR-519))
- IMPLEMENTS → SPEC `contracts/realization-envelopes/libvirt-qemu/guest-certified-appliance-v1.json` (Guest-certified realization envelope (guest-observed disclosures))
- IMPLEMENTS → GITHUB_ISSUE `776` (Issue #776: correct unrealized domain and SPN capability claims)
- IMPLEMENTS → GITHUB_ISSUE `716` (04: Add ASR-519 realization honesty conformance (ASR-519))
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-716-asr-519-realization-honesty-conformance-preflight.md` (ASR-519 realization honesty conformance design)
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/backend-conformance.md` (ASR-519 backend conformance contract)
- TESTS → TEST `implementations/go/conformance/realization/vectors_test.go`
- TESTS → TEST `implementations/go/contract/admission/envelope_relation_test.go`
- TESTS → TEST `implementations/go/contract/admission/envelope_witness_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1116` (Root-run libvirt init-script interface validation)
- IMPLEMENTS → GITHUB_ISSUE `1094` (Deterministic, preflighted, content-identified boot artifacts)
- IMPLEMENTS → GITHUB_ISSUE `1095` (Fresh operation-bound guest facts and exact memory evidence)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1094-libvirt-boot-artifact-reliability.md` (Boot-artifact evidence reliability)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1095-libvirt-guest-evidence-freshness.md` (Freshness and memory evidence architecture)
- DOCUMENTS → GITHUB_ISSUE `1105` (Guest service protocol honesty defect)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1105-libvirt-guest-service-protocol.md` (Protocol evidence boundary)
