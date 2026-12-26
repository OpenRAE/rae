---
id: ASR-525
title: "Observability Plane And Augmentation Disclosure Conformance"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
created_at: 2026-04-05T01:59:51.101356Z
updated_at: 2026-06-28T18:07:50.939628Z
---

# ASR-525 — Observability Plane And Augmentation Disclosure Conformance

## Statement

The ecosystem shall maintain conformance fixtures and checks that distinguish scenario-native observability, authored evidence requirements, and processor or backend augmentation, and that verify required augmentation disclosure where such claims apply.

## Rationale

The ecosystem needs executable checks against silent instrumentation and plane confusion, not just prose guidance about keeping these concerns separate.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `340` (Observability conformance corpus and independent-demand regression coverage)
- IMPLEMENTS → CODE `implementations/go/conformance/observability.go`
- IMPLEMENTS → CODE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CONFIG `contracts/profiles/backend/observability-evidence.json` (Opt-in fixture conformance contract set)
- IMPLEMENTS → GITHUB_ISSUE `128` (Issue #128 - Observability evidence conformance implementation)
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`
- TESTS → TEST `contracts/fixtures/experiment-core/experiment-run-v1/invalid/augmentation-without-affected-refs.json` (Semantic-invalid fixture for incomplete augmentation provenance)
