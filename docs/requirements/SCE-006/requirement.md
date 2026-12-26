---
id: SCE-006
title: "Isolated Batch Trial Scheduling"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-07-15T03:17:25.961655Z
updated_at: 2026-11-03T03:45:48.397489Z
---

# SCE-006 — Isolated Batch Trial Scheduling

## Statement

The RAE processor and runtime shall orchestrate and execute trials from an admitted experiment plan over the existing RAES single-scenario execution path. The external scheduler, including APTL, shall manage placement, isolation, timeouts, and cleanup only.

Scheduling shall default to serial execution. The SDL `trial_parallelism` value shall set the limit on concurrent trials. Every trial shall receive a clean or declared reusable initial state. Every trial shall receive deterministic ordering and identity, bounded timeouts, and verified cleanup. The scheduler shall not implement a second scenario lifecycle or a private comparison/scoring engine.

## Rationale

Batch execution is the apparatus mechanism that turns an RAES run allocation into executions. Isolation and clean-state guarantees are more important than throughput because cross-trial contamination invalidates experimental evidence.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `1624` (Correct trial orchestration ownership against ADR-084 and ADR-113)
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/scenario-variation-and-trial-realization.md` (Processor/runtime orchestration and external scheduler authority)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1624-trial-orchestration-ownership-preflight.md` (Trial orchestration ownership and existing security boundaries)
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml` (Explicit isolated-batch-scheduling phase under existing requirement governance)
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- DOCUMENTS → GITHUB_ISSUE `785` (SCE-006 — Isolated Batch Trial Scheduling)
- DOCUMENTS → GITHUB_ISSUE `788` (SCE-002: publish the admitted experiment trial-plan contract)
- DOCUMENTS → GITHUB_ISSUE `790` (SCE-002: integrate trial realization with SDL instantiation and run provenance)
- DOCUMENTS → SPEC `contracts/schemas/plans/admitted-trial-plan-v1.json` (Admitted trial-plan contract the batch scheduler consumes (serial default, authored trial_parallelism, cleanup, timeouts))
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_plan.go`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/batch-execution-receipt-v1.json` (SCE-006 published batch-execution-receipt-v1 contract (immutable per-attempt scheduling + cleanup evidence))
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/assigned-trial-v1.json` (Original admitted entry and authorized attempt assigned to an independent execution owner, issue #1870)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/assigned-trial-control-v1.json` (Retained cancellation and coordinator-authorized retry preparation for an assigned attempt, issue #1870)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/trial-outcome-v1.json` (Original lifecycle observations and operation facts returned to the admitted experiment, issue #1870)
- TESTS → TEST `implementations/go/contract/admission/scalar_test.go`
