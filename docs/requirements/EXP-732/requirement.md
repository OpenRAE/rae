---
id: EXP-732
title: "Realized Evidence Sources And Augmentation Provenance"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:59:50.853423Z
updated_at: 2026-09-15T00:00:00Z
---

# EXP-732 — Realized Evidence Sources And Augmentation Provenance

## Statement

The ecosystem shall preserve, as part of run and apparatus provenance, the authored evidence requirements, the realized evidence sources used to satisfy them, and any processor or backend augmentation added for capture, evaluation, or operation.

## Rationale

Honest experiment interpretation requires preserving not only what data were captured, but also how the capture requirement was satisfied and what augmentation was added along the way.

## Traceability

- DOCUMENTS → GITHUB_ISSUE `347` (Issue #347 — Multi-Organizational Authority And Governance Contracts)
- IMPLEMENTS → GITHUB_ISSUE `128` (Issue #128 - Observability evidence conformance implementation)
- DOCUMENTS → DOCUMENTATION `docs/research/experiment-core/issue-342-exp-732-evidence-source-augmentation-provenance-preflight-guardrails.md` (Evidence source augmentation provenance preflight guardrails)
- DOCUMENTS → DOCUMENTATION `docs/research/experiment-core/issue-342-exp-732-evidence-provenance-2026-09-15.md` (Current provenance implementation guardrails)
- IMPLEMENTS → GITHUB_ISSUE `342` (Evidence source and augmentation provenance joins)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/model_validators.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_evidence_records.go`
- IMPLEMENTS → DOCUMENTATION `specs/formal/experiment-core/README.md` (Evidence provenance chain and verification limits)
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml` (Scoped evidence-provenance ownership)
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/internal/contract/capture/capture_test.go`
- TESTS → TEST `implementations/go/internal/contract/sdlrules/runtime_inventory_test.go`
- TESTS → TEST `implementations/go/contract/admission/run_joins_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- TESTS → TEST `contracts/fixtures/experiment-core/experiment-run-v1/invalid/augmentation-without-affected-refs.json` (Semantic-invalid fixture for missing augmentation affected_refs)
