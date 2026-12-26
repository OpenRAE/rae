---
id: API-402
title: "Plain-Data Execution, Result, And History Contracts"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:40:04.988670Z
updated_at: 2026-10-21T00:00:00Z
---

# API-402 — Plain-data execution, result, and history contracts

## Statement

The ecosystem shall define plain-data contracts for submission, live execution state, results, and history.
These contracts shall be independent of implementation language.
They shall be distinct from archival run provenance artifacts.

## Rationale

Current state: implemented.
Portable live-execution contracts let separate implementations work together.
They do not share internal object models.
They keep live state distinct from experiment records.

## Traceability

- IMPLEMENTS → SPEC `contracts/schemas/control-plane/workflow-step-dispatch-v1.json` (Runtime step command.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/workflow-step-response-v1.json` (Bound terminal step response.)
- TESTS → TEST `implementations/go/backend/stub/components_test.go`
- DOCUMENTS → DOCUMENTATION `docs/migration/runtime-workflow-step-dispatch.md` (Backend migration.)

- CONSTRAINS → SPEC `specs/formal/runtime-contracts/README.md` (Runtime Contracts Overview.)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/workflow-results.md` (Workflow Result Contracts.)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/evaluator-results.md` (Evaluator Result Contracts.)
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
- DOCUMENTS → DOCUMENTATION `contracts/README.md` (Contracts Overview.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture.)
- CONSTRAINS → SPEC `contracts/schemas/control-plane/workflow-result-envelope-v1.json` (Workflow Result Envelope Schema.)
- CONSTRAINS → SPEC `contracts/schemas/control-plane/evaluation-result-envelope-v1.json` (Evaluation Result Envelope Schema.)
- CONSTRAINS → SPEC `contracts/schemas/control-plane/workflow-history-event-stream-v1.json` (Workflow History Event Stream Schema.)
- CONSTRAINS → SPEC `contracts/schemas/control-plane/evaluation-history-event-stream-v1.json` (Evaluation History Event Stream Schema.)
- CONSTRAINS → SPEC `contracts/schemas/snapshots/runtime-snapshot-v1.json` (Runtime Snapshot Schema.)

- IMPLEMENTS → GITHUB_ISSUE `1360` (Optional backend operation and supervision contract publication.)
- IMPLEMENTS → CODE_FILE `implementations/go/backend/operation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- TESTS → TEST `implementations/go/contract/admission/backend_history_test.go`
- TESTS → TEST `implementations/go/contract/admission/backend_test.go`
- TESTS → TEST `implementations/go/backend/operation_test.go`
- IMPLEMENTS → SPEC `specs/formal/runtime-contracts/backend-operation-supervision.md` (Normative carrier and cross-message semantics.)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/backend-operation-supervision.md` (Provider duties, migration and evidence limits.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1360-backend-operation-contracts-preflight.md` (Contract publication guardrails.)
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml` (Existing live-contract requirement admitted through control-plane governance.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/backend-operation-capabilities-v1.json` (backend-operation-capabilities-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/backend-operation-control-v1.json` (backend-operation-control-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/backend-operation-request-v1.json` (backend-operation-request-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/backend-operation-response-v1.json` (backend-operation-response-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/evaluation-history-event-stream-v1.json` (evaluation-history-event-stream-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/evaluation-result-envelope-v1.json` (evaluation-result-envelope-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/workflow-history-event-stream-v1.json` (workflow-history-event-stream-v1 published schema.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/workflow-result-envelope-v1.json` (workflow-result-envelope-v1 published schema.)
